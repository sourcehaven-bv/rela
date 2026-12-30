package entitymanager

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	"github.com/Sourcehaven-BV/rela/internal/acl"
	"github.com/Sourcehaven-BV/rela/internal/audit"
	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/store"
)

// authorizeCascadeRelations checks edge deletion rights on each source.
// Unconditional decisions are shared by relation type, source type, source
// face and family faces. Conditional grants require the specific source row.
// The first visible denial wins. A hidden denial is deferred and reported
// generically only if no visible denial follows.
func (m *Manager) authorizeCascadeRelations(
	ctx context.Context, tx store.Store, id string, self []*entity.Entity, incoming, outgoing []*entity.Relation,
) error {
	type subject struct {
		relType, fromType string
		fromFace          entity.Face
		familyFaces       string
	}
	decided := make(map[subject]error)
	sources, err := readCascadeSources(ctx, m, tx, incoming, outgoing)
	if err != nil {
		return err
	}

	check := func(rel *entity.Relation) error {
		if rel == nil {
			return nil
		}
		fam := sources.families[rel.From]
		sub := relationWriteSubject(m.deps.Meta, rel.Type, fam, "", rel.FromFace)
		key := subject{
			relType: rel.Type, fromType: sub.FromType, fromFace: rel.FromFace,
			familyFaces: fmt.Sprint(sub.FamilyFaces),
		}
		if sources.rowDependent[rel.From] {
			err := sources.authorize(rel.From, sub)
			if err != nil && decided[key] == nil {
				decided[key] = err
				recordDenied(ctx, m, err, acl.WriteRequest{Op: acl.OpDelete, Subject: sub})
			}
			return err
		}
		if err, done := decided[key]; done {
			return err
		}

		err := m.authorizeAndAudit(ctx, acl.WriteRequest{Op: acl.OpDelete, Subject: sub})
		decided[key] = err
		return err
	}

	vis := newEdgeVisibility(faceGateOf(m), tx)
	visErr := vis.seed(ctx, self)
	if visErr == nil {
		visErr = vis.load(ctx, append(append([]*entity.Relation(nil), incoming...), outgoing...))
	}
	var hiddenErr error
	judge := func(rel *entity.Relation, err error, describe func() error) error {
		if err == nil {
			return nil
		}
		if visErr == nil && vis.visible(rel) {
			return describe()
		}
		if hiddenErr == nil {
			hiddenErr = hiddenEdgeFailure(id, err)
		}
		return nil
	}

	for _, rel := range incoming {
		if entity.IsManagedName(rel.Type) {
			continue
		}
		err := check(rel)
		if jErr := judge(rel, err, func() error {
			return fmt.Errorf("cannot delete %s: its incoming %s relation from %s: %w",
				id, rel.Type, entity.FormatStateRef(rel.From, rel.FromFace), err)
		}); jErr != nil {
			return jErr
		}
	}
	for _, rel := range outgoing {
		err := check(rel)
		if jErr := judge(rel, err, func() error {
			return fmt.Errorf("cannot delete %s: its outgoing %s relation to %s: %w",
				id, rel.Type, rel.To, err)
		}); jErr != nil {
			return jErr
		}
	}
	if visErr != nil && hiddenErr != nil {
		slog.Error("entitymanager: cannot tell which relations the caller sees on a delete",
			"id", id, "error", visErr)
	}
	return hiddenErr
}

// cascadeCapture is what deleteEntityInTx hands back for the caller to act on
// AFTER the transaction closes: the incident relations the cascade destroyed,
// captured before the delete removed them.
type cascadeCapture struct {
	incoming []*entity.Relation
	outgoing []*entity.Relation
	owned    []ownedDeletion
}

// deleteEntityInTx is DeleteEntity's critical section: collect the incident
// relations, authorize every one a cascade would destroy, then delete.
//
// The caller audits the deletion on the same transaction. Version capture
// and alias notification follow the commit. See [deletion].
//
// guardedOwned is the set of owned ids the anchor guard checked, or nil when
// no guard ran.
func (m *Manager) deleteEntityInTx(
	ctx context.Context, tx store.Store, id string, cascade bool, authorized familyAuthorization,
	guardedOwned map[string]bool,
) (*store.DeleteResult, *cascadeCapture, error) {
	authorized.forgetRowDependent(m.deps.ACL)
	family, fErr := familyRows(ctx, tx, id)
	if fErr != nil {
		return nil, nil, fmt.Errorf("list faces of %q: %w", id, fErr)
	}
	if aErr := m.authorizeFamily(ctx, acl.OpDelete, id, family, authorized); aErr != nil {
		return nil, nil, aErr
	}

	incoming, cErr := collectIncidentRelations(ctx, tx, id, store.DirectionIncoming)
	if cErr != nil {
		return nil, nil, fmt.Errorf("collect incoming relations for %q: %w", id, cErr)
	}
	outgoing, cErr := collectIncidentRelations(ctx, tx, id, store.DirectionOutgoing)
	if cErr != nil {
		return nil, nil, fmt.Errorf("collect outgoing relations for %q: %w", id, cErr)
	}
	totalRelations := len(incoming) + len(outgoing)

	if totalRelations > 0 && !cascade {
		return nil, nil, ErrHasRelations
	}

	if cascade && totalRelations > 0 {
		if aErr := m.authorizeCascadeRelations(ctx, tx, id, nil, incoming, outgoing); aErr != nil {
			return nil, nil, aErr
		}
	}

	capture := &cascadeCapture{incoming: incoming, outgoing: outgoing}
	if cascade {
		owned, oErr := prepareOwnedDeletes(ctx, m, tx, id, outgoing)
		if oErr != nil {
			return nil, nil, oErr
		}
		if gErr := requireGuardedOwned(guardedOwned, owned); gErr != nil {
			return nil, nil, gErr
		}
		capture.owned = owned
		if dErr := deleteOwned(ctx, m, tx, id, owned); dErr != nil {
			return nil, capture, dErr
		}
		withoutRelationsOf(capture, owned)
	}

	res, delErr := tx.DeleteFamily(ctx, id, cascade)
	if delErr != nil {
		return res, capture, fmt.Errorf("delete entity: %w", delErr)
	}
	if aErr := m.authorizeFamily(ctx, acl.OpDelete, id, res.DeletedEntities, authorized); aErr != nil {
		return res, capture, aErr
	}
	return res, capture, nil
}

// DeleteEntity removes the entire family. With cascade enabled it also
// removes incident relations and owned entities. Without cascade, incident
// relations cause [ErrHasRelations] before deletion.
func (m *Manager) DeleteEntity(ctx context.Context, id string, cascade bool) (*entity.DeleteResult, error) {
	return deleteFamily(ctx, m, id, cascade, deleteExpect{})
}

// deleteFamily is [Manager.DeleteEntity], conditional on pre: the version
// compare runs inside the delete's transaction.
func deleteFamily(
	ctx context.Context, m *Manager, id string, cascade bool, pre deleteExpect,
) (*entity.DeleteResult, error) {
	ctx = withStoreAttribution(ctx)
	d, err := prepareFamilyDelete(ctx, m, id, cascade, pre)
	if err != nil {
		return nil, err
	}
	return runDeletion(ctx, m, d)
}

// auditFamilyDelete writes the audit records of the delete of family id on
// tx, in its transaction: exactly what the store reports deleting, then the
// owned entities that went with it. Cascade-deleted relations carry
// triggered_by so the log attributes them to this delete.
func auditFamilyDelete(
	ctx context.Context, m *Manager, tx store.Store, id string, cascade bool,
	res *store.DeleteResult, captured *cascadeCapture,
) error {
	cascadeCtx := ctx
	if cascade && len(res.DeletedRelations) > 0 {
		cascadeCtx = audit.WithTriggeredBy(ctx, "cascade:delete-entity:"+id)
	}
	for _, rel := range res.DeletedRelations {
		if err := m.recordRelationAudit(cascadeCtx, tx, audit.OpDeleteRelation, rel, "deleted"); err != nil {
			return err
		}
	}
	cascaded := 0
	if cascade {
		cascaded = len(res.DeletedRelations)
	}
	if err := m.recordFamilyDeleteAudit(ctx, tx, res.DeletedEntities, cascaded); err != nil {
		return err
	}
	if captured == nil {
		return nil
	}
	return auditOwnedDeletes(ctx, m, tx, id, captured.owned)
}

// recordFamilyDeleteAudit writes one delete-entity record per removed face.
// The audit subject has no face field, so a faced row names its face in the
// summary, as DeleteEntityFace does. The cascade count describes the family
// delete as a whole, so it goes on the first record only; repeating it would
// read as that many relations per face.
func (m *Manager) recordFamilyDeleteAudit(
	ctx context.Context, st store.Store, deleted []*entity.Entity, cascaded int,
) error {
	for i, e := range deleted {
		summary := "deleted"
		if !e.Face.IsImplicit() {
			summary = "deleted face " + string(e.Face)
		}
		if i == 0 && cascaded > 0 {
			summary = fmt.Sprintf("%s (cascade: %d relations)", summary, cascaded)
		}
		if err := m.recordEntityAudit(ctx, st, audit.OpDeleteEntity, e, summary); err != nil {
			return err
		}
	}
	return nil
}

// auditFaceDelete writes the audit records of the delete of the face row
// current on tx, in its transaction: the edges the store removed with it,
// then the face.
func auditFaceDelete(
	ctx context.Context, m *Manager, tx store.Store, current *entity.Entity, res *store.DeleteResult,
) error {
	cascadeCtx := ctx
	if len(res.DeletedRelations) > 0 {
		ref := entity.FormatStateRef(current.ID, current.Face)
		cascadeCtx = audit.WithTriggeredBy(ctx, "cascade:delete-face:"+ref)
	}
	for _, rel := range res.DeletedRelations {
		if err := m.recordRelationAudit(cascadeCtx, tx, audit.OpDeleteRelation, rel, "deleted"); err != nil {
			return err
		}
	}
	summary := fmt.Sprintf("deleted face %s", current.Face)
	if len(res.DeletedRelations) > 0 {
		summary = fmt.Sprintf("deleted face %s (cascade: %d relations)", current.Face, len(res.DeletedRelations))
	}
	return m.recordEntityAudit(ctx, tx, audit.OpDeleteEntity, current, summary)
}

// facesStillStored reports whether any row in deleted is still in the store,
// which after a failed Tx means the backend rolled the delete back. A read
// error counts as still stored: recording a delete that did not happen is
// the worse error for a log whose value is that it does not lie.
func facesStillStored(ctx context.Context, st store.Store, deleted []*entity.Entity) bool {
	for _, e := range deleted {
		_, err := st.GetEntity(ctx, entity.Ref{ID: e.ID, Face: e.Face})
		if err == nil {
			return true
		}
		if !errors.Is(err, store.ErrNotFound) {
			slog.Error("entitymanager: cannot tell whether a failed delete removed a face",
				"id", e.ID, "face", e.Face, "error", err)
			return true
		}
	}
	return false
}

// recordPartialCascade uses the store's actual removals after a failed
// delete to keep audit and version history consistent. Captured snapshots
// supply the previous values. The incident set alone cannot distinguish
// removed edges from survivors on a backend without rollback.
func (m *Manager) recordPartialCascade(
	ctx context.Context, cascadeTB string, res *store.DeleteResult, captured *cascadeCapture,
) {
	if res == nil || store.TxRollsBack(m.deps.Store) {
		return
	}
	if facesStillStored(ctx, m.deps.Store, res.DeletedEntities) {
		return
	}
	for _, e := range res.DeletedEntities {
		m.recordDeleteVersion(ctx, e)
	}
	_ = m.recordFamilyDeleteAudit(ctx, m.deps.Store, res.DeletedEntities, len(res.DeletedRelations))
	if len(res.DeletedRelations) == 0 {
		return
	}
	cascadeCtx := audit.WithTriggeredBy(ctx, cascadeTB)

	snapshots := make(map[string]*entity.Relation)
	if captured != nil {
		for _, rel := range append(append([]*entity.Relation{}, captured.incoming...), captured.outgoing...) {
			snapshots[relationKey(rel)] = rel
		}
	}

	for _, rel := range res.DeletedRelations {
		_ = m.recordRelationAudit(cascadeCtx, m.deps.Store, audit.OpDeleteRelation, rel, "deleted")

		snap := rel
		if s, ok := snapshots[relationKey(rel)]; ok {
			snap = s
		}
		m.recordRelationVersion(ctx, store.VersionOpDelete, snap, 0, "", "", cascadeTB)
	}
}

// preDeleteLineage reads the lineage ids of the relations incident to id,
// and with owned also to the entities id owns, before a delete's Tx. The
// versions are written after commit, when the rows are gone and the store
// can no longer resolve a lineage from the key. It reads outside the Tx
// because the recorder uses its own connection. An edge added in between
// gets 0, and the store resolves it as before. A failed read is logged and
// yields no ids: history bookkeeping never blocks a delete.
func preDeleteLineage(ctx context.Context, m *Manager, id string, owned bool) map[entity.RelationKey]int64 {
	if _, ok := m.deps.Observers.RelationVersions.(RelationLineageReader); !ok {
		return nil
	}
	ids, err := readPreDeleteLineage(ctx, m, id, owned)
	if err != nil {
		slog.Warn("relation_version.lineage_read_failed", "id", id, "error", err)
		return nil
	}
	return ids
}

// readPreDeleteLineage is preDeleteLineage with its error.
func readPreDeleteLineage(
	ctx context.Context, m *Manager, id string, owned bool,
) (map[entity.RelationKey]int64, error) {
	var keys []entity.RelationKey
	ids := []string{id}
	for i := 0; i < len(ids); i++ {
		for _, dir := range []store.Direction{store.DirectionIncoming, store.DirectionOutgoing} {
			rels, err := collectIncidentRelations(ctx, m.deps.Store, ids[i], dir)
			if err != nil {
				return nil, err
			}
			for _, r := range rels {
				keys = append(keys, r.Identity())
			}
			if owned && i == 0 && dir == store.DirectionOutgoing {
				ids = append(ids, ownedChildIDs(m.deps.Meta, id, rels)...)
			}
		}
	}
	return lineageIDs(ctx, m.deps.Observers.RelationVersions, keys)
}

// relationKey is the (from, type, to) identity of a relation, used to pair a
// store-reported deletion with its pre-delete snapshot.
func relationKey(r *entity.Relation) string {
	return r.From + "--" + r.Type + "--" + r.To
}

// readFaceToDelete reads the face a delete removes, mapping a missing row to
// [ErrEntityNotFound].
func readFaceToDelete(ctx context.Context, st store.Store, id string, face entity.Face) (*entity.Entity, error) {
	e, err := st.GetEntity(ctx, entity.Ref{ID: id, Face: face})
	if errors.Is(err, store.ErrNotFound) {
		return nil, fmt.Errorf("%w: %s", ErrEntityNotFound, entity.FormatStateRef(id, face))
	}
	return e, err
}

// DeleteEntityFace removes a named face and its outgoing content-scoped
// edges. An unreadable face returns [ErrEntityNotFound]. The bare face is
// invalid here. Use [Manager.DeleteEntity] to delete a whole family.
// The last readable face requires cascade consent for incident edges, even
// if hidden siblings survive. Only removal of the last stored face actually
// deletes all incident edges. Checks must never reveal hidden siblings.
func (m *Manager) DeleteEntityFace(
	ctx context.Context, id string, face entity.Face, cascade bool,
) (*entity.DeleteResult, error) {
	return deleteFace(ctx, m, id, face, cascade, deleteExpect{})
}

// deleteFace is [Manager.DeleteEntityFace], conditional on pre: the version
// compare runs inside the delete's transaction.
func deleteFace(
	ctx context.Context, m *Manager, id string, face entity.Face, cascade bool, pre deleteExpect,
) (*entity.DeleteResult, error) {
	ctx = withStoreAttribution(ctx)
	d, err := prepareFaceDelete(ctx, m, id, face, cascade, pre)
	if err != nil {
		return nil, err
	}
	return runDeletion(ctx, m, d)
}

// faceDeleteEdges determines the edges requiring authorization for id@face.
// Caller-visible siblings determine cascade checks. The store uses all
// siblings when deciding which edges to remove. Read both answers in the
// transaction that performs the deletion.
func faceDeleteEdges(
	ctx context.Context, tx store.Store, id string, face entity.Face, readableSiblings map[entity.Face]bool,
) (incoming, outgoing []*entity.Relation, callerLast, storedLast bool, err error) {
	siblings, err := store.FamilyHeaders(ctx, tx, id)
	if err != nil {
		return nil, nil, false, false, fmt.Errorf("read the faces of %q: %w", id, err)
	}
	callerLast, storedLast = faceLastness(siblings, face, readableSiblings)
	var tails []*entity.Face
	switch {
	case storedLast:
		tails = []*entity.Face{nil}
	case callerLast:
		identity, own := entity.ImplicitFace, face
		tails = []*entity.Face{&identity, &own}
	default:
		own := face
		tails = []*entity.Face{&own}
	}
	for _, tail := range tails {
		rels, cErr := collectRelations(ctx, tx,
			store.RelationQuery{EntityID: id, Direction: store.DirectionOutgoing, FromFace: tail})
		if cErr != nil {
			return nil, nil, false, false, fmt.Errorf("collect outgoing relations for %q: %w",
				entity.FormatStateRef(id, face), cErr)
		}
		outgoing = append(outgoing, rels...)
	}
	if callerLast {
		incoming, err = collectRelations(ctx, tx, store.RelationQuery{
			EntityID: id, Direction: store.DirectionIncoming,
		})
		if err != nil {
			return nil, nil, false, false, fmt.Errorf("collect incoming relations for %q: %w", id, err)
		}
	}
	return incoming, outgoing, callerLast, storedLast, nil
}

// readableSiblingFaces returns the faces of id other than face that gate
// admits; every one for a nil gate. A gate error is returned.
func readableSiblingFaces(
	ctx context.Context, gate faceReadGate, st store.Store, id string, face entity.Face,
) (map[entity.Face]bool, error) {
	headers, err := store.FamilyHeaders(ctx, st, id)
	if err != nil {
		return nil, fmt.Errorf("read the faces of %q: %w", id, err)
	}
	out := make(map[entity.Face]bool, len(headers))
	var set readableFaceSet
	if gate != nil && len(headers) > 0 {
		set, err = askFaceGate(ctx, gate,
			idsByType(headers, func(h store.EntityHeader) (string, string) { return h.Type, h.ID }))
		if err != nil {
			return nil, err
		}
	}
	for _, h := range headers {
		if h.Face == face {
			continue
		}
		out[h.Face] = gate == nil || set.readable(h.Type, id, h.Face)
	}
	return out, nil
}

// requireAuthorizedEdges reports an error when deleted holds an edge that is
// in neither authorized set. Edges are matched on their full identity,
// tail face included.
func requireAuthorizedEdges(deleted []*entity.Relation, authorized ...[]*entity.Relation) error {
	ok := make(map[entity.RelationKey]bool)
	for _, set := range authorized {
		for _, r := range set {
			ok[r.Identity()] = true
		}
	}
	for _, r := range deleted {
		if !ok[r.Identity()] {
			return fmt.Errorf("delete face: the store removed %s --%s--> %s, which was not authorized",
				entity.FormatStateRef(r.From, r.FromFace), r.Type, r.To)
		}
	}
	return nil
}
