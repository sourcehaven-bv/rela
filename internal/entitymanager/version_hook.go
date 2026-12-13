package entitymanager

import (
	"context"
	"log/slog"

	"github.com/Sourcehaven-BV/rela/internal/audit"
	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/metamodel"
	"github.com/Sourcehaven-BV/rela/internal/principal"
	"github.com/Sourcehaven-BV/rela/internal/store"
)

// VersionRecorder captures a synchronous entity version at the write
// choke-point. Only rename and delete are recorded here: they carry
// information a later reconciliation sweep cannot reconstruct — a rename's
// old->new id link, and a delete's pre-delete state (the row is gone before any
// sweep runs). create/update are captured by the backend's periodic sweep.
//
// This is a consumer-side interface (declared where it is used, not next to the
// implementation): Manager depends on exactly the one method it calls. The
// postgres wiring supplies a pgstore-backed recorder; other backends supply a
// no-op (or leave it nil). Capture is best-effort — a recorder error must never
// fail the underlying write — so the method returns an error only for the hook
// to log, not to propagate.
type VersionRecorder interface {
	// RecordVersion persists one entity version. proj is the render-schema
	// projection JSON the snapshot was taken under and projHash its content
	// hash (from metamodel.NewRenderProjection(meta).Hash()).
	RecordVersion(ctx context.Context, v VersionRecord) error
}

// VersionRecord is one entity version to capture: the snapshot state, the op,
// the rename predecessor id (rename only), attribution, and the render-schema
// projection the snapshot was taken under.
type VersionRecord struct {
	EntityID string
	// Face is the content state (face) this record captures; zero is the
	// default face (TKT-C1XUA8).
	Face   entity.Face
	Op     store.VersionOp
	PrevID string // rename only: the entity's former id
	// PrevFace is the face a conversion moved this row from. It counts only
	// when HasPrevFace is set, because the zero face is a real face; the pair
	// mirrors store.VersionInput.
	PrevFace      entity.Face
	HasPrevFace   bool
	Type          string
	Content       string
	Properties    map[string]any
	SchemaHash    string
	Projection    []byte
	PrincipalUser string
	PrincipalTool string
	TriggeredBy   string
	Proposal      store.Proposal // zero for a direct write
}

// recordDeleteVersion captures e's pre-delete state as a delete version.
func (m *Manager) recordDeleteVersion(ctx context.Context, e *entity.Entity) {
	recordVersion(ctx, m, VersionRecord{Op: store.VersionOpDelete}, e)
}

// recordVersion fills rec from e's current state and dispatches it to the
// recorder; the caller sets only the op and the lineage fields (PrevID,
// PrevFace, HasPrevFace). No-op when no recorder is wired (fs/mem builds).
// Attribution is read from ctx exactly like audit — never from a
// caller-supplied field — so a version row cannot carry a forged principal.
// Failure is logged, never propagated: versioning must not block a write.
func recordVersion(ctx context.Context, m *Manager, rec VersionRecord, e *entity.Entity) {
	if m.deps.VersionRecorder == nil {
		return
	}
	op := rec.Op
	// PER-STATE (TKT-C1XUA8): the Step-1 skip is gone. entity_versions now
	// keys (entity_id, face, vseq), so a state capture gets its own
	// lineage instead of interleaving with the family's other faces, and
	// the face travels on the record below.
	proj := metamodel.NewRenderProjection(m.deps.Meta)
	projJSON, err := proj.JSON()
	// Never fail the write over versioning — log and skip this capture.
	if err != nil { // coverage-ignore-start: defensive: RenderProjection.JSON is json.Marshal
		// over only strings/bools/slices/maps, which cannot error (see
		// projection.go); no seam to inject a failing projection
		slog.Error("version.projection_marshal_failed", "op", op, "id", e.ID, "error", err)
		return
	} // coverage-ignore-end
	p := principal.From(ctx)
	rec.EntityID, rec.Face, rec.Type = e.ID, e.Face, e.Type
	rec.Content, rec.Properties = e.Content, e.Properties
	rec.SchemaHash, rec.Projection = proj.Hash(), projJSON
	rec.PrincipalUser, rec.PrincipalTool = p.User, p.Tool
	rec.TriggeredBy = audit.TriggeredByFrom(ctx)
	rec.Proposal = storeProposal(ctx)
	if err := m.deps.VersionRecorder.RecordVersion(ctx, rec); err != nil {
		slog.Error("version.record_failed", "op", op, "id", e.ID, "error", err)
	}
}

// RelationVersionRecorder captures a synchronous relation version at the write
// choke-point. Like VersionRecorder it records only rename/delete — the ops the
// backend's reconciliation sweep cannot reconstruct (a delete's pre-delete state,
// since the row is gone before any sweep runs; a rename's pre-rename endpoints).
// create/update are captured by the sweep. A consumer-side interface: Manager
// depends on exactly the one method it calls; the postgres wiring supplies a
// pgstore-backed recorder, other backends a nil.
type RelationVersionRecorder interface {
	// RecordRelationVersion persists one relation version. Best-effort — an
	// error is returned only for the hook to log, never to fail the write.
	RecordRelationVersion(ctx context.Context, v RelationVersionRecord) error
}

// RelationVersionRecord is one relation version to capture: the snapshot state,
// the op, the pre-rename endpoints (rename only), attribution, and the
// render-schema projection the snapshot was taken under.
type RelationVersionRecord struct {
	From string

	// FromFace is the SOURCE face the captured edge is tailed at (zero =
	// the default tail). It is what lets the store resolve the right
	// lineage: a triple with no face names the default tail, so without it
	// a state-tailed capture would be filed under a different edge's
	// history (TKT-JAROC3).
	FromFace entity.Face

	Type          string
	To            string
	Op            store.VersionOp
	PrevFrom      string // rename only: the relation's former from endpoint
	PrevTo        string // rename only: the relation's former to endpoint
	Content       string
	Properties    map[string]any
	SchemaHash    string
	Projection    []byte
	PrincipalUser string
	PrincipalTool string
	TriggeredBy   string
	Proposal      store.Proposal // zero for a direct write

	// RecordID is the edge's surrogate lineage id, read while its row still
	// existed. Zero asks the store to resolve it from the key, which is only
	// right while the row exists ([RelationLineageReader]).
	RecordID int64
}

// recordRelationVersion builds a RelationVersionRecord from a relation's state
// and dispatches it. No-op when no recorder is wired. Attribution is read from
// ctx (never a caller-supplied field). triggeredBy overrides the ctx-derived
// value when non-empty (a cascade delete attributes each relation to the entity
// delete that triggered it). recordID is the lineage id read earlier, for a
// capture made after the row is gone (ReplaceRelations); zero lets the store
// resolve it from the key. Failure is logged, never propagated.
func (m *Manager) recordRelationVersion(
	ctx context.Context, op store.VersionOp, r *entity.Relation, recordID int64,
	prevFrom, prevTo, triggeredBy string,
) {
	if m.deps.RelationVersionRecorder == nil {
		return
	}
	// PER-TAIL (TKT-JAROC3): the skip is gone. The tail travels on the record
	// below, exactly as the face travels on an entity's VersionRecord, so the
	// store resolves the state-tailed edge's OWN lineage rather than the
	// default tail's. Before this, a faced capture had to be dropped — a
	// triple with no face names the default tail, so filing it would have
	// interleaved two edges' histories.
	proj := metamodel.NewRenderProjection(m.deps.Meta)
	projJSON, err := proj.JSON()
	if err != nil { // coverage-ignore-start: defensive: RenderProjection.JSON is json.Marshal over only
		// strings/bools/slices/maps, which cannot error (see projection.go); no seam to inject a failing projection
		slog.Error("relation_version.projection_marshal_failed",
			"op", op, "from", r.From, "type", r.Type, "to", r.To, "error", err)
		return
	} // coverage-ignore-end
	tb := audit.TriggeredByFrom(ctx)
	if triggeredBy != "" {
		tb = triggeredBy
	}
	p := principal.From(ctx)
	rec := RelationVersionRecord{
		From:          r.From,
		FromFace:      r.FromFace,
		Type:          r.Type,
		To:            r.To,
		Op:            op,
		PrevFrom:      prevFrom,
		PrevTo:        prevTo,
		Content:       r.Content,
		Properties:    r.Properties,
		SchemaHash:    proj.Hash(),
		Projection:    projJSON,
		PrincipalUser: p.User,
		PrincipalTool: p.Tool,
		TriggeredBy:   tb,
		Proposal:      storeProposal(ctx),
		RecordID:      recordID,
	}
	if err := m.deps.RelationVersionRecorder.RecordRelationVersion(ctx, rec); err != nil {
		slog.Error("relation_version.record_failed",
			"op", op, "from", r.From, "type", r.Type, "to", r.To, "error", err)
	}
}
