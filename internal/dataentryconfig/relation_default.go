package dataentryconfig

import (
	"encoding/json"
	"fmt"
	"slices"

	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/metamodel"
)

// RelationDefault is the `default:` of a relation field: an entity id, or
// [AssignUser] for the signed-in user's entity (TKT-LT8Q3M6).
//
// On the wire it is only `has_default: true`. The value needs the caller's
// identity and read rights, so the client asks `/_assign?form=` for it.
type RelationDefault string

// MarshalJSON writes whether a default is set, never its value.
func (d RelationDefault) MarshalJSON() ([]byte, error) { return json.Marshal(d != "") }

// DefaultRelations returns the relation fields that have a default, those of
// every wizard step included.
func (f Form) DefaultRelations() []FormRelation {
	all := slices.Clone(f.Relations)
	for _, step := range f.Steps {
		all = append(all, step.Relations...)
	}
	return slices.DeleteFunc(all, func(r FormRelation) bool { return r.Default == "" })
}

// checkRelationDefaults checks the relation defaults of one form. Only an
// outgoing relation takes one, once per form: the resolved values are keyed by
// relation name and become outgoing edges of the new entity.
func checkRelationDefaults(formID string, f Form, meta *metamodel.Metamodel) []string {
	var errs []string
	seen := map[string]bool{}
	for _, r := range f.DefaultRelations() {
		at := fmt.Sprintf("form %q: relation %q default", formID, r.Relation)
		dir := r.Direction
		if dir == "" {
			dir, _ = InferDirection(f.EntityType, r.Relation, meta)
		}
		if dir.IsIncoming() {
			errs = append(errs, at+": only an outgoing relation takes a default")
		}
		if seen[r.Relation] {
			errs = append(errs, at+": set it on one field of the form")
		}
		seen[r.Relation] = true
		if msg := relationDefaultError(string(r.Default)); msg != "" {
			errs = append(errs, at+": "+msg)
		}
	}
	return errs
}

func relationDefaultError(val string) string {
	if val == AssignUser {
		return ""
	}
	if val == AssignTarget {
		return fmt.Sprintf("%q is only available on a page assign", AssignTarget)
	}
	addr, err := entity.ParseAddress(val)
	if err != nil {
		return fmt.Sprintf("%q is not an entity id or %s", val, AssignUser)
	}
	if _, named := addr.Named(); named {
		return fmt.Sprintf("%q names a face; use the entity id alone", val)
	}
	return ""
}
