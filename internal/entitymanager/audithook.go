package entitymanager

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Sourcehaven-BV/rela/internal/audit"
	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/principal"
	"github.com/Sourcehaven-BV/rela/internal/store"
)

// recordEntityAudit emits one audit record for an entity create /
// update / delete success.
//
// Property *names* may appear in the summary; property *values* never
// do — defense against secrets accidentally stored in properties.
func (m *Manager) recordEntityAudit(
	ctx context.Context, st store.Store, op string, e *entity.Entity, summary string,
) error {
	if e == nil { // coverage-ignore: defensive: every in-package caller (Create/Update/Delete/Apply) passes a non-nil
		// entity; unreachable via any write op
		return nil
	}
	return emitWrite(ctx, m.deps, st, audit.Stamp(ctx, audit.Record{
		Time: time.Now().UTC(),
		Op:   op,
		Subject: &audit.Subject{
			Kind: "entity",
			Type: e.Type,
			ID:   e.ID,
			Face: e.Face.String(),
		},
		Principal:   principal.From(ctx),
		TriggeredBy: audit.TriggeredByFrom(ctx),
		AssertedBy:  audit.AssertedByFrom(ctx),
		Summary:     summary,
	}))
}

// recordUpdateAudit emits the update_entity record of a write from old to
// e, with the old and new values of the properties that changed
// ([audit.Record.Values]). The summary names only those properties.
func recordUpdateAudit(
	ctx context.Context, deps Deps, st store.Store, old, e *entity.Entity, summary string,
) error {
	var oldProps map[string]any
	if old != nil {
		oldProps = old.Properties
	}
	return emitWrite(ctx, deps, st, audit.Stamp(ctx, audit.Record{
		Time: deps.Clock().UTC(),
		Op:   audit.OpUpdateEntity,
		Subject: &audit.Subject{
			Kind: "entity",
			Type: e.Type,
			ID:   e.ID,
			Face: e.Face.String(),
		},
		Principal:   principal.From(ctx),
		TriggeredBy: audit.TriggeredByFrom(ctx),
		AssertedBy:  audit.AssertedByFrom(ctx),
		Summary:     summary,
		Values:      audit.FieldChanges(oldProps, e.Properties, changedNames(oldProps, e.Properties)),
	}))
}

// recordRelationAudit emits one audit record for a relation create /
// update / delete success.
func (m *Manager) recordRelationAudit(
	ctx context.Context, st store.Store, op string, rel *entity.Relation, summary string,
) error {
	if rel == nil { // coverage-ignore: defensive: every in-package caller passes a non-nil relation; unreachable via
		// any write op
		return nil
	}
	return emitWrite(ctx, m.deps, st, audit.Stamp(ctx, audit.Record{
		Time: time.Now().UTC(),
		Op:   op,
		Subject: &audit.Subject{
			Kind:         "relation",
			RelationType: rel.Type,
			FromID:       rel.From,
			FromFace:     rel.FromFace.String(),
			ToID:         rel.To,
		},
		Principal:   principal.From(ctx),
		TriggeredBy: audit.TriggeredByFrom(ctx),
		AssertedBy:  audit.AssertedByFrom(ctx),
		Summary:     summary,
	}))
}

// recordRenameAudit emits the rename record with Before / After
// populated and Subject empty. The schema asymmetry is intentional —
// rename is the only op where the identity changes, so it's the only
// op that needs two subjects.
//
// Rename preserves entity type, so both Before and After are derived
// from the post-rename entity (oldID + after.Type for Before,
// after.ID + after.Type for After). Callers that lose the
// post-rename fetch log via slog and skip the audit — never silently.
//
// A rename moves every face, and each face gets its own record, naming its
// face in the subjects and in the summary.
func (m *Manager) recordRenameAudit(ctx context.Context, st store.Store, oldID string, after *entity.Entity) error {
	if after == nil { // coverage-ignore: defensive: only caller is familyRename.record, which passes the rows a
		// post-rename family read returned
		return nil
	}
	summary := "renamed"
	if !after.Face.IsImplicit() {
		summary = "renamed face " + string(after.Face)
	}
	return emitWrite(ctx, m.deps, st, audit.Stamp(ctx, audit.Record{
		Time: time.Now().UTC(),
		Op:   audit.OpRenameEntity,
		Before: &audit.Subject{
			Kind: "entity",
			Type: after.Type,
			ID:   oldID,
			Face: after.Face.String(),
		},
		After: &audit.Subject{
			Kind: "entity",
			Type: after.Type,
			ID:   after.ID,
			Face: after.Face.String(),
		},
		Principal:   principal.From(ctx),
		TriggeredBy: audit.TriggeredByFrom(ctx),
		AssertedBy:  audit.AssertedByFrom(ctx),
		Summary:     summary,
	}))
}

// recordMentionRewriteAudit records that a rename rewrote another entity's
// body, on a store that rewrites mention text (TKT-J6GISC3). The store edits
// the body below the ACL, so this record is the trail of that edit: it names
// the rewritten row, carries the renamer as principal, and says which rename
// caused it in TriggeredBy.
func recordMentionRewriteAudit(
	ctx context.Context, m *Manager, st store.Store, oldID, newID string, rw entity.MentionRewrite,
) error {
	summary := "rewrote mentions of " + oldID + " to " + newID
	if !rw.Face.IsImplicit() {
		summary += " in face " + string(rw.Face)
	}
	return emitWrite(ctx, m.deps, st, audit.Stamp(ctx, audit.Record{
		Time:        time.Now().UTC(),
		Op:          audit.OpUpdateEntity,
		Subject:     &audit.Subject{Kind: "entity", Type: rw.Type, ID: rw.ID, Face: rw.Face.String()},
		Principal:   principal.From(ctx),
		TriggeredBy: "rename:" + oldID + "->" + newID,
		AssertedBy:  audit.AssertedByFrom(ctx),
		Summary:     summary,
	}))
}

// contentChanged is the part of an update summary that says the body changed.
// The change list of package visibility reads it. [joinNames] escapes a
// semicolon in a property name, so a name does not read as this part.
const contentChanged = "; content"

const (
	updatedPrefix = "updated: "
	// summaryLimit is the longest summary written here. It stays below
	// [audit.FieldLimit], so a reader can tell a whole summary from a cut one.
	summaryLimit = audit.FieldLimit - 1
)

// updateEntitySummary builds an update-entity record's Summary
// from the old / new entity state: "updated: prop1,prop2" with the
// properties that changed, or "updated" when none did, then
// [contentChanged] when the body changed.
func updateEntitySummary(oldE, newE *entity.Entity) string {
	if oldE == nil || newE == nil { // coverage-ignore: defensive: only caller UpdateEntity passes the fetched oldEntity
		// and the non-nil update target, both non-nil
		return "updated"
	}
	content := contentPart(oldE, newE)
	return updatedNames(changedNames(oldE.Properties, newE.Properties), summaryLimit-len(content)) + content
}

// updatedNames is "updated: " with names, or "updated" without any, in at
// most limit characters.
func updatedNames(names []string, limit int) string {
	if len(names) == 0 {
		return "updated"
	}
	return updatedPrefix + joinNames(names, limit-len(updatedPrefix))
}

// nameEscaper escapes what separates the parts of a summary, and the escape
// character itself.
var nameEscaper = strings.NewReplacer(`\`, `\\`, ",", `\,`, ";", `\;`)

// joinNames joins property names with commas for a summary, so that a reader
// can split them again whatever they hold. A name that does not fit in limit
// characters is left out whole, and [audit.MoreNames] then ends the list.
func joinNames(names []string, limit int) string {
	escaped := make([]string, len(names))
	for i, n := range names {
		escaped[i] = nameEscaper.Replace(n)
	}
	if all := strings.Join(escaped, ","); utf8.RuneCountInString(all) <= limit {
		return all
	}
	left := limit - utf8.RuneCountInString(audit.MoreNames)
	kept := make([]string, 0, len(names)+1)
	for _, n := range escaped {
		if size := utf8.RuneCountInString(n) + 1; size <= left {
			kept = append(kept, n)
			left -= size
		}
	}
	return strings.Join(append(kept, audit.MoreNames), ",")
}

// contentPart is [contentChanged] when the body differs between old and e.
// Nil: accepted for old, an unknown state that claims no change.
func contentPart(old, e *entity.Entity) string {
	if old == nil || old.Content == e.Content {
		return ""
	}
	return contentChanged
}

// updateRelationSummary builds an update-relation record's Summary
// from the pre- / post-update relation meta maps.
func updateRelationSummary(oldProps, newProps map[string]any) string {
	return updatedNames(changedNames(oldProps, newProps), summaryLimit)
}

// cloneProperties returns a shallow copy of props. Used to snapshot
// pre-update state for change-summary computation.
func cloneProperties(props map[string]any) map[string]any {
	if props == nil {
		return nil
	}
	out := make(map[string]any, len(props))
	maps.Copy(out, props)
	return out
}

// changedNames returns the sorted names of the properties that changed
// between old and new. Used to construct the summary for update-entity /
// update-relation records. Property VALUES are never included — keys only.
//
// "Changed" means: the stringified values differ. fmt.Sprint
// stringification is good enough for change detection in summaries —
// we're not relying on this for correctness elsewhere.
func changedNames(oldProps, newProps map[string]any) []string {
	seen := make(map[string]bool, len(oldProps)+len(newProps))
	for k := range oldProps {
		seen[k] = true
	}
	for k := range newProps {
		seen[k] = true
	}
	var changed []string
	for k := range seen {
		if fmt.Sprint(oldProps[k]) != fmt.Sprint(newProps[k]) {
			changed = append(changed, k)
		}
	}
	slices.Sort(changed)
	return changed
}
