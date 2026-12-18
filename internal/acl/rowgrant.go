package acl

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/Sourcehaven-BV/rela/internal/entity"
)

// This file holds the grants of a role that apply to some rows of a type
// only (TKT-3X3P163). In acl.yaml a `read:`, `update:` or `delete:` entry may
// be a mapping with a condition on the row's own properties:
//
//	read:
//	  - type: initiative
//	    when: "entity.privacy == 'team'"
//
// Such an entry never enters the plain verb lists. It sits in
// [RoleDef.Rows], so code that reads only the lists denies. Every decision
// about a stored row goes through [RowRoles] (rowroles.go), which puts the
// entries whose condition holds back on a copy of the role. The read gate
// turns them into query branches instead (readquery.go).

// RowGrant is one verb grant of a role that holds on some rows only.
type RowGrant struct {
	Verb Verb
	// Entry is the type the grant names, or `type@face`.
	Entry string
	// When is the condition. It is empty on an `update`, `delete`, `rename`
	// or `convert` entry that was written without one: such an entry is here
	// because the role reads the type conditionally, and a role never changes
	// a row it cannot read.
	When string
	// Condition is When compiled by [CompileRowConditions].
	Condition *GrantCondition
}

// Type is the entity type the grant names.
func (g RowGrant) Type() string { return grantTypeOf(g.Entry) }

// coversFace reports whether the entry reaches the row at face. A bare read
// entry reaches every face, a bare write entry the implicit face only, as in
// the plain lists.
func (g RowGrant) coversFace(face entity.Face) bool {
	_, f, named, err := parseStateGrant(g.Entry)
	switch {
	case err != nil:
		return false
	case named:
		return f == face
	default:
		return g.Verb == VerbRead || face.IsImplicit()
	}
}

// rowGrantKeys are the keys of a conditional entry.
var rowGrantKeys = []string{"type", "when"}

// roleKeys are the keys of a role in acl.yaml. A key outside this list fails
// the load: a misspelled restriction would otherwise be dropped silently.
var roleKeys = []string{
	"description", "create", "update", "delete", "convert", "rename", "read", "permissions",
	"fields", "visible", "options", "relations",
}

// conditionalVerbs are the role keys whose entries may carry a `when:`.
var conditionalVerbs = map[string]Verb{"read": VerbRead, "update": VerbUpdate, "delete": VerbDelete}

// UnmarshalYAML splits the conditional entries of `read:`, `update:` and
// `delete:` into [RoleDef.Rows] and refuses an unknown key.
func (r *RoleDef) UnmarshalYAML(node *yaml.Node) error {
	type raw RoleDef
	if node.Kind != yaml.MappingNode {
		return node.Decode((*raw)(r))
	}
	plain := *node
	plain.Content = mergedPairs(node)
	var rows []RowGrant
	for i := 0; i+1 < len(plain.Content); i += 2 {
		key := plain.Content[i]
		if !slices.Contains(roleKeys, key.Value) {
			return fmt.Errorf("role at line %d: unknown key %q (want %s)",
				key.Line, key.Value, strings.Join(roleKeys, ", "))
		}
		verb, ok := conditionalVerbs[key.Value]
		if !ok {
			continue
		}
		list, found, err := splitRowGrants(verb, plain.Content[i+1])
		if err != nil {
			return err
		}
		plain.Content[i+1] = list
		rows = append(rows, found...)
	}
	var out raw
	if err := plain.Decode(&out); err != nil {
		return err
	}
	*r = RoleDef(out)
	r.Rows = rows
	return nil
}

// mergedPairs returns the key and value nodes of a mapping with its YAML
// merge keys (`<<: *anchor`) resolved, so a merged key is checked like one
// written in place. A key of the mapping itself wins over a merged one, and
// an earlier merge over a later one. The result is a new slice.
func mergedPairs(node *yaml.Node) []*yaml.Node {
	var out []*yaml.Node
	has := func(name string) bool {
		for i := 0; i < len(out); i += 2 {
			if out[i].Value == name {
				return true
			}
		}
		return false
	}
	var merges []*yaml.Node
	for i := 0; i+1 < len(node.Content); i += 2 {
		switch key, value := node.Content[i], node.Content[i+1]; {
		case key.Tag != "!!merge":
			out = append(out, key, value)
		case value.Kind == yaml.SequenceNode:
			merges = append(merges, value.Content...)
		default:
			merges = append(merges, value)
		}
	}
	for _, m := range merges {
		if m.Kind == yaml.AliasNode {
			m = m.Alias
		}
		pairs := mergedPairs(m)
		for i := 0; i+1 < len(pairs); i += 2 {
			if !has(pairs[i].Value) {
				out = append(out, pairs[i], pairs[i+1])
			}
		}
	}
	return out
}

// splitRowGrants returns node without its mapping entries, and those entries.
func splitRowGrants(verb Verb, node *yaml.Node) (*yaml.Node, []RowGrant, error) {
	if node.Kind == yaml.AliasNode {
		node = node.Alias
	}
	if node.Kind != yaml.SequenceNode {
		return node, nil, nil
	}
	plain := *node
	plain.Content = nil
	var rows []RowGrant
	for _, item := range node.Content {
		entry := item
		if entry.Kind == yaml.AliasNode {
			entry = entry.Alias
		}
		if entry.Kind != yaml.MappingNode {
			plain.Content = append(plain.Content, item)
			continue
		}
		if err := rejectUnknownGrantKeys(entry, string(verb), rowGrantKeys...); err != nil {
			return nil, nil, err
		}
		var fields struct {
			Type string `yaml:"type"`
			When string `yaml:"when"`
		}
		if err := entry.Decode(&fields); err != nil {
			return nil, nil, err
		}
		if isBlank(fields.Type) {
			return nil, nil, fmt.Errorf("%s grant at line %d: names no type", verb, entry.Line)
		}
		if isBlank(fields.When) {
			return nil, nil, fmt.Errorf("%s grant at line %d: %q has no `when:`; "+
				"write the type as a plain entry to grant it on every row", verb, entry.Line, fields.Type)
		}
		rows = append(rows, RowGrant{Verb: verb, Entry: strings.TrimSpace(fields.Type), When: fields.When})
	}
	return &plain, rows, nil
}

// rowsFor returns the role's row grants of verb on entityType.
func (r RoleDef) rowsFor(verb Verb, entityType string) []RowGrant {
	var out []RowGrant
	for _, g := range r.Rows {
		if g.Verb == verb && g.Type() == entityType {
			out = append(out, g)
		}
	}
	return out
}

// ReadsConditionally reports whether the role reads some rows of entityType
// under a condition.
func (r RoleDef) ReadsConditionally(entityType string) bool {
	return len(r.rowsFor(VerbRead, entityType)) > 0
}

// Widest returns the role with its conditional entries in the plain verb
// lists, as if every condition held. It is the most the role can grant on a
// row, for a report or a load check that asks "can this ever be allowed". It
// must never decide about a row: ask [RowRoles].
func (r RoleDef) Widest() RoleDef {
	r.Read = append(slices.Clip(r.Read), r.rowEntries(VerbRead)...)
	r.Update = append(slices.Clip(r.Update), r.rowEntries(VerbUpdate)...)
	r.Delete = append(slices.Clip(r.Delete), r.rowEntries(VerbDelete)...)
	r.Rename = append(slices.Clip(r.Rename), r.rowEntries(VerbRename)...)
	r.Convert = append(slices.Clip(r.Convert), r.rowEntries(VerbConvert)...)
	r.Rows = nil
	return r
}

// rowEntries returns the entries of the role's row grants of verb.
func (r RoleDef) rowEntries(verb Verb) []string {
	var out []string
	for _, g := range r.Rows {
		if g.Verb == verb {
			out = append(out, g.Entry)
		}
	}
	return out
}

// normalizeRowGrants moves the plain write entries of a type that the same
// role reads conditionally into [RoleDef.Rows]: a role never changes a row it
// cannot read. It writes nothing when there is nothing to move, so a shared
// policy may pass through it again.
func normalizeRowGrants(p *Policy) {
	for _, name := range sortedRoleNames(p.Roles) {
		role := p.Roles[name]
		moved := false
		take := func(verb Verb, list []string) []string {
			if !slices.ContainsFunc(list, func(e string) bool { return role.ReadsConditionally(grantTypeOf(e)) }) {
				return list
			}
			moved = true
			keep := make([]string, 0, len(list))
			for _, e := range list {
				if !role.ReadsConditionally(grantTypeOf(e)) {
					keep = append(keep, e)
					continue
				}
				role.Rows = append(slices.Clip(role.Rows), RowGrant{Verb: verb, Entry: e})
			}
			return keep
		}
		if len(role.Rows) == 0 {
			continue
		}
		role.Update = take(VerbUpdate, role.Update)
		role.Delete = take(VerbDelete, role.Delete)
		role.Rename = take(VerbRename, role.Rename)
		role.Convert = take(VerbConvert, role.Convert)
		if moved {
			p.Roles[name] = role
		}
	}
}

// validateRowGrants checks the conditional entries of every role, as far as
// that needs no schema.
func validateRowGrants(p *Policy) error {
	for _, name := range sortedRoleNames(p.Roles) {
		role := p.Roles[name]
		writesAny := slices.ContainsFunc(
			slices.Concat(role.Update, role.Delete, role.Rename, role.Convert),
			func(e string) bool { return grantTypeOf(e) == "*" },
		)
		for _, g := range role.Rows {
			if g.Verb == VerbRead && writesAny {
				return fmt.Errorf("roles.%s: reads %q under a condition and also grants a write on %q; "+
					"name the types it writes, because a role never changes a row it cannot read", name, g.Entry, "*")
			}
			if err := validateRowGrant(role, g); err != nil {
				return fmt.Errorf("roles.%s: %s: %w", name, g.Verb, err)
			}
		}
	}
	return nil
}

func validateRowGrant(role RoleDef, g RowGrant) error {
	typ, face, named, err := parseStateGrant(g.Entry)
	switch {
	case err != nil:
		return err
	case strings.HasPrefix(g.Entry, WorldGrantPrefix):
		return fmt.Errorf("%q names a world; a `when:` applies to the rows of one entity type", g.Entry)
	case typ == "*":
		return fmt.Errorf("%q cannot carry a `when:`; name the entity type, because the condition "+
			"reads a property of that type", g.Entry)
	case entity.IsManagedName(typ):
		return fmt.Errorf("%q: an entity type starting with %q is reserved for rela", g.Entry, entity.ManagedPrefix)
	}
	if g.When != "" {
		if twin := unconditionalTwin(role, g.Verb, typ, face, named); twin != "" {
			return fmt.Errorf("%q has a `when:`, but the entry %q grants the same rows without one; "+
				"remove one of them", g.Entry, twin)
		}
	}
	switch g.Verb {
	case VerbUpdate, VerbDelete:
		if !readsFaceSomewhere(role, typ, face) {
			return fmt.Errorf("%q is not covered by a read entry of the same role; "+
				"a role changes only the rows it reads", g.Entry)
		}
	default:
	}
	return nil
}

// unconditionalTwin returns the plain entry of role that grants verb on the
// rows a conditional entry for typ names, or "". A bare read entry reaches
// every face, so it overlaps with an entry for any face. A plain write entry
// that [normalizeRowGrants] moved is still a plain entry.
func unconditionalTwin(role RoleDef, verb Verb, typ string, face entity.Face, named bool) string {
	list := slices.Clone(map[Verb][]string{VerbRead: role.Read, VerbUpdate: role.Update, VerbDelete: role.Delete}[verb])
	for _, g := range role.Rows {
		if g.Verb == verb && g.When == "" {
			list = append(list, g.Entry)
		}
	}
	for _, e := range list {
		if e == "*" && (verb == VerbRead || face.IsImplicit()) {
			return e
		}
		if grantTypeOf(e) != typ {
			continue
		}
		same := isStateGrant(e) == named && (!named || e == typ+entity.StateRefSeparator+string(face))
		if same || (verb == VerbRead && (!isStateGrant(e) || !named)) {
			return e
		}
	}
	return ""
}

// readsFaceSomewhere reports whether role reads the face of typ on some row,
// with or without a condition. The implicit face of an entry stands for a
// type without faces, which any read entry of the type covers.
func readsFaceSomewhere(role RoleDef, typ string, face entity.Face) bool {
	if faces, all := roleReadFaces(role, typ); all || slices.Contains(faces, face) {
		return true
	}
	return slices.ContainsFunc(role.rowsFor(VerbRead, typ), func(g RowGrant) bool { return g.coversFace(face) })
}

// RowConditionCompiler compiles the `when:` of a conditional grant on
// entityType. The wiring site supplies it, because compiling needs the
// predicate engine and the schema.
type RowConditionCompiler func(entityType, source string) (*GrantCondition, error)

// CompileRowConditions compiles the `when:` of every conditional `read:`,
// `update:` and `delete:` entry and checks that the role itself may read the
// properties it names. Like [CompileGrantConditions] it compiles every entry
// and writes only one that has no condition yet.
//
// Nil: compile is rejected when the policy declares any conditional entry.
func CompileRowConditions(p *Policy, compile RowConditionCompiler) error {
	for _, name := range sortedRoleNames(p.Roles) {
		role := p.Roles[name]
		rows := slices.Clone(role.Rows)
		changed := false
		for i, g := range rows {
			if g.When == "" {
				continue
			}
			cond, err := compileRowCondition(p, role, g, compile)
			if err != nil {
				return fmt.Errorf("roles.%s: %s: %s: when: %w", name, g.Verb, g.Entry, err)
			}
			if g.Condition == nil {
				rows[i].Condition, changed = cond, true
			}
		}
		if changed {
			role.Rows = rows
			p.Roles[name] = role
		}
	}
	return nil
}

func compileRowCondition(p *Policy, role RoleDef, g RowGrant, compile RowConditionCompiler) (*GrantCondition, error) {
	if compile == nil {
		return nil, errors.New("needs a condition compiler")
	}
	cond, err := compile(g.Type(), g.When)
	if err != nil {
		return nil, err
	}
	if cond == nil || len(cond.Terms) == 0 {
		return nil, errors.New("compiled to no condition")
	}
	for _, t := range cond.Terms {
		if err := t.CheckShape(); err != nil {
			return nil, err
		}
	}
	for _, prop := range cond.Properties() {
		if err := conditionPropertyShown(p, role, g.Type(), prop); err != nil {
			return nil, err
		}
	}
	cond.Source = g.When
	return cond, nil
}

// conditionPropertyShown refuses a condition on a property that the role's
// own `visible:` block or a client ceiling can hide. Which rows the role sees
// would then tell its holder the hidden value.
func conditionPropertyShown(p *Policy, role RoleDef, entityType, prop string) error {
	if grants, declared := role.Visible[entityType]; declared && !showsUnconditionally(grants, prop) {
		return fmt.Errorf("the role's visible: block for %q does not show %q on every row; "+
			"which rows the role reaches would reveal the value", entityType, prop)
	}
	for _, name := range slices.Sorted(maps.Keys(p.ClientBaselines)) {
		b := p.ClientBaselines[name]
		for key, fields := range b.Visible {
			if grantKeyApplies(key, entityType) && !slices.Contains(fields, prop) {
				return fmt.Errorf("client_baselines.%s.visible hides %q of %q; which rows the role reaches "+
					"would reveal the value", name, prop, entityType)
			}
		}
		for key, fields := range b.Redact {
			if grantKeyApplies(key, entityType) && slices.Contains(fields, prop) {
				return fmt.Errorf("client_baselines.%s.redact hides %q of %q; which rows the role reaches "+
					"would reveal the value", name, prop, entityType)
			}
		}
	}
	return nil
}

// checkRowConditions is the [NewDeclarative] check: every conditional entry
// has a compiled condition.
func checkRowConditions(p *Policy) error {
	for _, name := range sortedRoleNames(p.Roles) {
		for _, g := range p.Roles[name].Rows {
			if g.When != "" && g.Condition == nil {
				return fmt.Errorf("roles.%s: %s: %s: `when:` was not compiled "+
					"(CompileRowConditions must run before NewDeclarative)", name, g.Verb, g.Entry)
			}
		}
	}
	return nil
}

// rowConds holds the conditions of one request, per entity type and per
// condition text, bound to its read time. A type without row grants is
// absent.
type rowConds map[string]map[string]boundCond

// bindRowConds binds every conditional entry of p at at. An entry without a
// compiled condition is bound to "no row matches".
func bindRowConds(p *Policy, at time.Time) rowConds {
	var out rowConds
	for _, role := range p.Roles {
		for _, g := range role.Rows {
			typ := g.Type()
			if out == nil {
				out = rowConds{}
			}
			if out[typ] == nil {
				out[typ] = map[string]boundCond{}
			}
			if _, done := out[typ][g.When]; done || g.When == "" {
				continue
			}
			if g.Condition == nil {
				out[typ][g.When] = boundCond{}
				continue
			}
			preds, ok := g.Condition.Bind(at)
			out[typ][g.When] = boundCond{preds: preds, ok: ok}
		}
	}
	return out
}
