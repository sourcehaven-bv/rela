package triggers

import (
	"fmt"
	"slices"
	"strings"

	"github.com/Sourcehaven-BV/rela/internal/metamodel"
	"github.com/Sourcehaven-BV/rela/internal/predicate"
	"github.com/Sourcehaven-BV/rela/internal/predicatefns"
)

// NotifyAction is a compiled `notify` action.
type NotifyAction struct {
	// Pile is the declared pile key.
	Pile string
	// Reason is a key of the pile's reasons, or empty.
	Reason string
	// About is [AboutTarget] or empty. Empty puts the triggering entity on
	// the pile.
	About string
	// To are the recipient specs; the recipients are their union.
	To []NotifyTarget
}

// AboutTarget is the `notify.about:` value that puts a relation's target on
// the pile instead of its source, the entity a relation rule fires on.
const AboutTarget = "target"

// The `notify.to.end:` values: the relation's source or its target is the
// recipient.
const (
	EndSource = "source"
	EndTarget = "target"
)

// NotifyTarget is one recipient spec of a `notify` action. It holds one of:
// Property, read on the triggering entity or, with Via, on the entities the
// path reaches; Via alone, whose reached entities are the recipients; or
// End, one end of the relation a relation rule fires on.
type NotifyTarget struct {
	// Via is the relation path as written.
	Via []string
	// Type picks the last hop's type; it is valid only with Via.
	Type string
	// Property holds the recipient on the entity the path reaches.
	Property string
	// End is [EndSource] or [EndTarget].
	End string
	// hops is Via resolved for each trigger entity type, filled at load.
	hops map[string][]NotifyHop
}

// NotifyHop is one resolved hop of a notify path: the canonical relation and
// whether it is walked backwards (TO -> FROM).
type NotifyHop struct {
	Relation string
	Incoming bool
	// Target is the entity type the hop lands on. Only entities of the
	// last hop's Target are recipients' holders.
	Target string
}

// NotificationToSend is one planned `notify` action. The cascade finds the
// recipients, then pushes the entity the action is about onto each one's
// declared pile; nothing is written while planning.
type NotificationToSend struct {
	// Pile is the declared pile key; Reason a key of its reasons, or empty.
	Pile   string
	Reason string
	// Recipients are where the recipients come from. The cascade takes
	// their union.
	Recipients []RecipientSource
	// AboutID is the id of the entity the pile item is about, every stored
	// row of it. Empty means the triggering entity.
	AboutID string `json:",omitempty"`
	// AutomationName is the originating automation, for the log line.
	AutomationName string
}

// RecipientSource is one resolved recipient spec. Hops lead from the
// triggering entity to the entities that hold the recipient in Property;
// with an empty Property the entities reached are the recipients. With no
// hops, Owners already holds the recipients.
type RecipientSource struct {
	Hops     []NotifyHop `json:",omitempty"`
	Property string      `json:",omitempty"`
	Owners   []string    `json:",omitempty"`
}

// resolveNotifyPaths resolves every notify path for each type its automation
// triggers on, and checks that the recipient property exists where the path
// ends. With personType set, a path without a property must end on it. A
// path that cannot resolve is a load error: a notification that can never
// reach anyone must not load silently.
func resolveNotifyPaths(meta *metamodel.Metamodel, automations []Rule, personType string) error {
	if meta == nil {
		return nil
	}
	for ai := range automations {
		auto := &automations[ai]
		for di := range auto.Do {
			n := auto.Do[di].Notify
			if n == nil {
				continue
			}
			for ti := range n.To {
				if err := resolveNotifyTarget(meta, auto, &n.To[ti], personType); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func resolveNotifyTarget(meta *metamodel.Metamodel, auto *Rule, spec *NotifyTarget, personType string) error {
	if spec.End != "" {
		return checkNotifyEnd(meta, auto, spec.End, personType)
	}
	spec.hops = make(map[string][]NotifyHop, len(auto.On.Entity))
	for _, from := range auto.On.Entity {
		target, hops, err := resolveNotifyPath(meta, from, spec)
		if err != nil {
			return fmt.Errorf("trigger %q: notify from %q: %w", auto.Name, from, err)
		}
		if spec.Property == "" {
			if personType != "" && !canBePerson(meta, []string{target}, personType) {
				return fmt.Errorf("trigger %q: notify: `to.via` without `to.property` reaches %q, "+
					"but the recipients must be %q records (acl.yaml user_entity_type)", auto.Name, target, personType)
			}
		} else if def, ok := meta.GetEntityDef(target); ok {
			if _, has := def.Properties[spec.Property]; !has {
				return fmt.Errorf("trigger %q: notify: %q has no property %q to hold the recipient",
					auto.Name, target, spec.Property)
			}
		}
		spec.hops[from] = hops
	}
	return nil
}

// checkNotifyEnd refuses `to.end:` naming a relation end that cannot hold a
// person record.
func checkNotifyEnd(meta *metamodel.Metamodel, auto *Rule, end, personType string) error {
	if personType == "" {
		return nil
	}
	for _, name := range []string{auto.On.RelationCreated, auto.On.RelationRemoved} {
		def, ok := meta.GetRelationDef(name)
		if !ok {
			continue
		}
		types := def.From
		if end == EndTarget {
			types = def.To
		}
		if len(types) > 0 && !canBePerson(meta, types, personType) {
			return fmt.Errorf("trigger %q: notify: `to.end: %s` of %q is never a %q record "+
				"(acl.yaml user_entity_type)", auto.Name, end, name, personType)
		}
	}
	return nil
}

// canBePerson reports whether a record of one of types can be a personType
// record, with abstract names on either side expanded to their variants.
func canBePerson(meta *metamodel.Metamodel, types []string, personType string) bool {
	persons := metamodel.ExpandTypeNames(meta, []string{personType})
	return slices.ContainsFunc(metamodel.ExpandTypeNames(meta, types), func(t string) bool {
		return slices.Contains(persons, t)
	})
}

func resolveNotifyPath(meta *metamodel.Metamodel, from string, spec *NotifyTarget) (string, []NotifyHop, error) {
	if len(spec.Via) == 0 {
		return from, nil, nil
	}
	resolved, err := predicatefns.ResolveTraversal(meta, from, predicate.TraversalSpec{
		Subject: "entity", Path: spec.Via, EntityType: spec.Type,
	})
	if err != nil {
		return "", nil, err
	}
	hops := make([]NotifyHop, len(resolved))
	for i, h := range resolved {
		hops[i] = NotifyHop{Relation: h.Relation, Incoming: h.Incoming, Target: h.Target}
	}
	return resolved[len(resolved)-1].Target, hops, nil
}

// planNotify appends a notify action to result.Notifications. A spec that
// yields no recipients is left out, and an action with none is not
// planned. A path from a type the load did not resolve is skipped.
func (e *Engine) planNotify(n NotifyAction, event Event, result *Result, automationName string) {
	planned := NotificationToSend{Pile: n.Pile, Reason: n.Reason, AutomationName: automationName}
	if n.About == AboutTarget {
		if event.Relation == nil {
			return
		}
		planned.AboutID = event.Relation.To
	}
	for _, spec := range n.To {
		if src, ok := recipientSource(spec, event); ok {
			planned.Recipients = append(planned.Recipients, src)
		}
	}
	if len(planned.Recipients) == 0 {
		return
	}
	result.Notifications = append(result.Notifications, planned)
}

// recipientSource resolves one spec for event; false means it has no
// recipients.
func recipientSource(spec NotifyTarget, event Event) (RecipientSource, bool) {
	switch {
	case spec.End != "":
		if event.Relation == nil {
			return RecipientSource{}, false
		}
		id := event.Relation.From
		if spec.End == EndTarget {
			id = event.Relation.To
		}
		return RecipientSource{Owners: []string{id}}, id != ""
	case len(spec.Via) == 0:
		owners := PropertyOwners(event.Entity.Properties[spec.Property])
		return RecipientSource{Property: spec.Property, Owners: owners}, len(owners) > 0
	default:
		hops, ok := spec.hops[event.Entity.Type]
		return RecipientSource{Hops: hops, Property: spec.Property}, ok
	}
}

// PropertyOwners reads the recipients from a property value: a string or a
// list of strings, trimmed, empty values and duplicates dropped.
func PropertyOwners(v any) []string {
	var raw []string
	switch t := v.(type) {
	case string:
		raw = []string{t}
	case []string:
		raw = t
	case []any:
		for _, x := range t {
			if s, ok := x.(string); ok {
				raw = append(raw, s)
			}
		}
	}
	out := make([]string, 0, len(raw))
	for _, s := range raw {
		s = strings.TrimSpace(s)
		if s != "" && !slices.Contains(out, s) {
			out = append(out, s)
		}
	}
	return out
}
