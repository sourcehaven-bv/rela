package entitymanager

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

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
func (m *Manager) recordUpdateAudit(
	ctx context.Context, st store.Store, old, e *entity.Entity, summary string,
) error {
	var oldProps map[string]any
	if old != nil {
		oldProps = old.Properties
	}
	return emitWrite(ctx, m.deps, st, audit.Stamp(ctx, audit.Record{
		Time: time.Now().UTC(),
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

// updateEntitySummary builds an update-entity record's Summary
// from the old / new entity state. Returns "updated" if no
// property names changed (content-only edit or no diff at all);
// otherwise "updated: prop1,prop2,...".
func updateEntitySummary(oldE, newE *entity.Entity) string {
	if oldE == nil || newE == nil { // coverage-ignore: defensive: only caller UpdateEntity passes the fetched oldEntity
		// and the non-nil update target, both non-nil
		return "updated"
	}
	names := changedPropertyNames(oldE.Properties, newE.Properties)
	if names == "" {
		return "updated"
	}
	return "updated: " + names
}

// updateRelationSummary builds an update-relation record's Summary
// from the pre- / post-update relation meta maps.
func updateRelationSummary(oldProps, newProps map[string]any) string {
	names := changedPropertyNames(oldProps, newProps)
	if names == "" {
		return "updated"
	}
	return "updated: " + names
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

// changedPropertyNames returns the sorted, comma-joined names of
// properties that changed between old and new. Used to construct the
// summary for update-entity / update-relation records. Property
// VALUES are never included — keys only.
//
// "Changed" means: the stringified values differ. fmt.Sprint
// stringification is good enough for change detection in summaries —
// we're not relying on this for correctness elsewhere.
func changedPropertyNames(oldProps, newProps map[string]any) string {
	return strings.Join(changedNames(oldProps, newProps), ",")
}

// changedNames returns the sorted names of the properties that changed
// between old and new, as [changedPropertyNames] judges them.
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
