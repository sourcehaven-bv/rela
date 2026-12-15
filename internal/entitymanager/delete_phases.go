package entitymanager

import (
	"context"
	"fmt"
	"slices"

	"github.com/Sourcehaven-BV/rela/internal/acl"
	"github.com/Sourcehaven-BV/rela/internal/audit"
	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/metamodel"
	"github.com/Sourcehaven-BV/rela/internal/store"
)

// deletion is one delete, split so that a caller can run the parts of
// several writes together. A prepare function has read, gated and authorized
// the addressed rows; writeDelete authorizes the relations and owned entities.
//
// Everything external stays out of writeDelete: the version recorder uses its own
// connection, so a version written inside the transaction would survive a
// rollback, and slow work there would hold up every writer.
type deletion interface {
	// guardDelete asks the channel guard, which may detach channels, and
	// reads what recordDelete needs. It runs after the authorization, so that
	// a refusal detaches nothing, and before the transaction, so that a block
	// writes nothing. The version is compared later; undoDelete covers that.
	guardDelete(ctx context.Context) error
	// writeDelete checks again, deletes and audits on tx. It sees the rows
	// and edges that the store deletes, so what it authorizes is what goes. On
	// the file store an edit of a file can still land in between.
	writeDelete(ctx context.Context, tx store.Store) error
	// undoDelete undoes guardDelete after writeDelete or its transaction
	// failed with err, and audits what a store that cannot roll back deleted
	// (issue #929).
	undoDelete(ctx context.Context, err error)
	// recordDelete tells the subscribers and, for a hard delete, writes the
	// versions. It runs after the commit, or at once when the delete joined
	// the transaction of its caller.
	recordDelete(ctx context.Context) *entity.DeleteResult
}

// runDeletion runs the phases of d in one transaction, or in the one that ctx
// carries.
func runDeletion(ctx context.Context, m *Manager, d deletion) (*entity.DeleteResult, error) {
	if err := d.guardDelete(ctx); err != nil {
		return nil, err
	}
	if err := auditTx(ctx, m.deps, true, func(txCtx context.Context, tx store.Store) error {
		return d.writeDelete(txCtx, tx)
	}); err != nil {
		d.undoDelete(ctx, err)
		return nil, err
	}
	return d.recordDelete(ctx), nil
}

// familyToDelete reads every face of id and authorizes deleting each one:
// one face would let a grant on `policy@draft` remove `policy@published`
// (BUG-1YN750). The read gate comes first, so that a denial never confirms
// that an entity exists. A store error is returned as it is: reported as a
// miss, it would skip the ACL check.
func familyToDelete(ctx context.Context, m *Manager, id string) ([]*entity.Entity, familyAuthorization, error) {
	family, err := familyRows(ctx, m.deps.Store, id)
	if err != nil {
		return nil, nil, err
	}
	if len(family) == 0 {
		return nil, nil, fmt.Errorf("%w: %s", ErrEntityNotFound, id)
	}
	if err := requireReadableRow(ctx, faceGateOf(m), id, family); err != nil {
		return nil, nil, err
	}
	authorized := make(familyAuthorization, len(family))
	if err := m.authorizeFamily(ctx, acl.OpDelete, id, family, authorized); err != nil {
		return nil, nil, err
	}
	return family, authorized, nil
}

// familyDeletion deletes an entity with all its faces, and with cascade its
// relations and owned entities.
type familyDeletion struct {
	m          *Manager
	id         string
	cascade    bool
	pre        deleteExpect
	authorized familyAuthorization

	undo         anchorUndo
	guardedOwned map[string]bool
	lineage      map[entity.RelationKey]int64

	res      *store.DeleteResult
	captured *cascadeCapture
}

func prepareFamilyDelete(
	ctx context.Context, m *Manager, id string, cascade bool, pre deleteExpect,
) (*familyDeletion, error) {
	_, authorized, err := familyToDelete(ctx, m, id)
	if err != nil {
		return nil, err
	}
	return &familyDeletion{m: m, id: id, cascade: cascade, pre: pre, authorized: authorized}, nil
}

func (d *familyDeletion) guardDelete(ctx context.Context) error {
	var err error
	if d.undo, d.guardedOwned, err = guardFamilyDelete(ctx, d.m, d.id, d.cascade); err != nil {
		return err
	}
	d.lineage = preDeleteLineage(ctx, d.m, d.id, d.cascade)
	return nil
}

// writeDelete collects, authorizes and deletes the relations under one
// serialization: the store derives the set again and deletes that one, so a
// set authorized outside would let a concurrent edge go without a check.
// Reads of the ACL use the outer store, which does not deadlock on fsstore
// (TestTx_ReadsViaOuterHandleDoNotDeadlock).
func (d *familyDeletion) writeDelete(ctx context.Context, tx store.Store) error {
	if err := d.pre.check(ctx, tx); err != nil {
		return err
	}
	var err error
	d.res, d.captured, err = d.m.deleteEntityInTx(ctx, tx, d.id, d.cascade, d.authorized, d.guardedOwned)
	if err != nil {
		return err
	}
	return auditFamilyDelete(ctx, d.m, tx, d.id, d.cascade, d.res, d.captured)
}

// undoDelete records a partial cascade with the labels of a complete one.
func (d *familyDeletion) undoDelete(ctx context.Context, err error) {
	undoFailedDelete(ctx, d.m, d.undo, err)
	d.m.recordPartialCascade(ctx, "cascade:delete-entity:"+d.id, d.res, d.captured)
	if d.captured == nil {
		return
	}
	label := ownerDeleteTrigger(d.id)
	for _, o := range d.captured.owned {
		d.m.recordPartialCascade(audit.WithTriggeredBy(ctx, label), label, o.res, o.capture)
	}
}

// recordDelete writes a delete version per face, because each face has its own
// history, and per relation: the store deletes those in bulk, so this is the
// only place they get one (RR-181AFY). A crash before it loses the markers.
// The CalDAV alias service keeps its reference to a deleted entity as a
// tombstone, so that a stale client cannot bring the entity back.
func (d *familyDeletion) recordDelete(ctx context.Context) *entity.DeleteResult {
	for _, e := range d.res.DeletedEntities {
		d.m.recordDeleteVersion(ctx, e)
	}
	d.m.notifyAliasesOfDelete(ctx, d.id)
	notifyDeletedStates(ctx, d.m.deps.AliasRewriter, d.res.DeletedEntities)
	out := &entity.DeleteResult{
		DeletedEntities:  d.res.DeletedEntities,
		DeletedRelations: d.res.DeletedRelations,
	}
	if d.captured == nil {
		return out
	}
	label := "cascade:delete-entity:" + d.id
	for _, rel := range slices.Concat(d.captured.incoming, d.captured.outgoing) {
		d.m.recordRelationVersion(ctx, store.VersionOpDelete, rel, d.lineage[rel.Identity()], "", "", label)
	}
	recordOwnedDeletes(ctx, d.m, d.id, d.captured.owned, d.lineage)
	for _, o := range d.captured.owned {
		out.DeletedEntities = append(out.DeletedEntities, o.res.DeletedEntities...)
		out.DeletedRelations = append(out.DeletedRelations, o.res.DeletedRelations...)
	}
	return out
}

// softDeletion marks an entity with all its faces, its relations and its
// owned entities as deleted. The rows stay restorable, so the channels stay
// attached and there is nothing to undo.
type softDeletion struct {
	m          *Manager
	id         string
	pre        deleteExpect
	authorized familyAuthorization
	// current is the first face, as read before the transaction.
	current *entity.Entity
	marked  familyChange
}

func prepareSoftDelete(ctx context.Context, m *Manager, id string, pre deleteExpect) (*softDeletion, error) {
	if !SupportsSoftDelete(m) {
		return nil, ErrSoftDeleteUnsupported
	}
	family, authorized, err := familyToDelete(ctx, m, id)
	if err != nil {
		return nil, err
	}
	return &softDeletion{m: m, id: id, pre: pre, authorized: authorized, current: family[0]}, nil
}

func (d *softDeletion) guardDelete(ctx context.Context) error { return checkSoftDelete(ctx, d.m, d.id) }

func (d *softDeletion) writeDelete(ctx context.Context, tx store.Store) error {
	if err := d.pre.check(ctx, tx); err != nil {
		return err
	}
	if err := softDeleteInTx(ctx, d.m, tx, d.id, d.authorized, &d.marked); err != nil {
		return err
	}
	return auditSoftDelete(ctx, d.m, tx, d.id, d.current, d.marked)
}

// undoDelete records the marks that stayed on a store that cannot roll back. Only
// the best-effort sink is wired on such a store, and it never fails.
func (d *softDeletion) undoDelete(ctx context.Context, _ error) {
	if store.TxRollsBack(d.m.deps.Store) {
		return
	}
	d.marked.keep(func(r *store.DeleteResult) bool {
		return !facesStillStored(ctx, d.m.deps.Store, r.DeletedEntities)
	})
	_ = auditSoftDelete(ctx, d.m, d.m.deps.Store, d.id, d.current, d.marked)
	recordSoftDelete(ctx, d.m, d.current, d.marked)
}

func (d *softDeletion) recordDelete(ctx context.Context) *entity.DeleteResult {
	return recordSoftDelete(ctx, d.m, d.current, d.marked)
}

// faceDeletion deletes one face, and with the last face the entity.
type faceDeletion struct {
	m       *Manager
	id      string
	face    entity.Face
	cascade bool
	pre     deleteExpect
	// current is the face as last read. writeDelete replaces it with the row it
	// deletes, so that the version and the audit hold that one (BUG-J3PBFN).
	current *entity.Entity
	// readableSiblings is read before the transaction, because the gate may
	// need a second connection. A face that appears later counts as
	// unreadable, which only makes the checks stricter.
	readableSiblings map[entity.Face]bool

	guards  faceDeleteGuard
	lineage map[entity.RelationKey]int64

	res                *store.DeleteResult
	lastFace           bool
	incoming, outgoing []*entity.Relation
}

// prepareFaceDelete reads the face and authorizes deleting it. The read gate
// comes first, so that a denial never confirms that the face exists.
func prepareFaceDelete(
	ctx context.Context, m *Manager, id string, face entity.Face, cascade bool, pre deleteExpect,
) (*faceDeletion, error) {
	if face.IsImplicit() {
		return nil, fmt.Errorf("delete face: %s names the bare face; delete the entity instead", id)
	}
	current, err := readFaceToDelete(ctx, m.deps.Store, id, face)
	if err != nil {
		return nil, err
	}
	gate := faceGateOf(m)
	if rErr := requireReadableRow(ctx, gate, entity.FormatStateRef(id, face), []*entity.Entity{current}); rErr != nil {
		return nil, rErr
	}
	d := &faceDeletion{m: m, id: id, face: face, cascade: cascade, pre: pre, current: current}
	if aErr := d.authorizeFaceDelete(ctx, current); aErr != nil {
		return nil, aErr
	}
	if d.readableSiblings, err = readableSiblingFaces(ctx, gate, m.deps.Store, id, face); err != nil {
		return nil, err
	}
	return d, nil
}

func (d *faceDeletion) authorizeFaceDelete(ctx context.Context, e *entity.Entity) error {
	return d.m.authorizeAndAudit(ctx, acl.WriteRequest{
		Op:      acl.OpDelete,
		Subject: acl.NewEntitySubject(e.Type, d.id, e.Face),
	})
}

func (d *faceDeletion) guardDelete(ctx context.Context) error {
	var err error
	if d.guards, err = guardFaceDelete(ctx, d.m, d.id, d.face, d.cascade, d.readableSiblings); err != nil {
		return err
	}
	d.lineage = preDeleteLineage(ctx, d.m, d.id, false)
	return nil
}

// writeDelete authorizes again when the type changed since the first read, or
// when the row's own values decide the verdict (TKT-3X3P163). The
// store decides again whether this is the last face; an edge it removed that
// was not authorized fails the delete, which a transactional store rolls back.
func (d *faceDeletion) writeDelete(ctx context.Context, tx store.Store) error {
	if err := d.pre.check(ctx, tx); err != nil {
		return err
	}
	inTx, err := readFaceToDelete(ctx, tx, d.id, d.face)
	if err != nil {
		return err
	}
	if inTx.Type != d.current.Type || acl.WriteDependsOnRow(d.m.deps.ACL, inTx.Type) {
		if aErr := d.authorizeFaceDelete(ctx, inTx); aErr != nil {
			return aErr
		}
	}
	d.current = inTx
	d.incoming, d.outgoing, d.lastFace, err = d.guards.txEdges(
		ctx, d.m, tx, d.id, d.face, d.cascade, d.readableSiblings)
	if err != nil {
		return err
	}
	if d.res, err = tx.DeleteFace(ctx, entity.Ref{ID: d.id, Face: d.face}); err != nil {
		return fmt.Errorf("delete face: %w", err)
	}
	if eErr := requireAuthorizedEdges(d.res.DeletedRelations, d.incoming, d.outgoing); eErr != nil {
		return eErr
	}
	return auditFaceDelete(ctx, d.m, tx, d.current, d.res)
}

func (d *faceDeletion) undoDelete(ctx context.Context, err error) {
	undoFailedDelete(ctx, d.m, d.guards.undo, err)
	d.m.recordPartialCascade(ctx, "cascade:delete-entity:"+d.id, d.res,
		&cascadeCapture{incoming: d.incoming, outgoing: d.outgoing})
}

// recordDelete also releases the files that only this face referenced (RR-0SD5ER).
// With the last face the store removes every file itself.
func (d *faceDeletion) recordDelete(ctx context.Context) *entity.DeleteResult {
	d.m.recordDeleteVersion(ctx, d.current)
	notifyAliasesOfFaceDelete(ctx, d.m.deps.AliasRewriter, d.id, d.face)
	notifyDeletedStates(ctx, d.m.deps.AliasRewriter, []*entity.Entity{d.current})
	if d.lastFace {
		d.m.notifyAliasesOfDelete(ctx, d.id)
	}
	label := "cascade:delete-face:" + entity.FormatStateRef(d.id, d.face)
	for _, rel := range d.res.DeletedRelations {
		d.m.recordRelationVersion(ctx, store.VersionOpDelete, rel, d.lineage[rel.Identity()], "", "", label)
	}
	if len(metamodel.FileProperties(d.m.deps.Meta, d.current.Type)) > 0 {
		releaseUnreferencedFiles(ctx, d.m.deps, d.id)
	}
	return &entity.DeleteResult{
		DeletedEntities:  []*entity.Entity{d.current},
		DeletedRelations: d.res.DeletedRelations,
	}
}
