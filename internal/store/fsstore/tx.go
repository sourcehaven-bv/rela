package fsstore

import (
	"context"
	"io"

	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/store"
)

// Tx and the txMu write serialization (store.Transactor, DEC-8UIL0).
//
// fsstore meets the Tx contract with the reduced single-user guarantees
// the decision allows for filesystem deployments: mutual exclusion only.
// Tx holds txMu for the whole callback; every exported write method
// takes txMu briefly before doing its normal work, so an open Tx
// excludes ordinary writers and vice versa. There is NO rollback (an
// error from fn leaves earlier writes applied — the filesystem cannot
// promise crash atomicity either) and events/observer notifications are
// emitted inline per write, exactly as outside a Tx. The watcher's
// reconciliation of external file edits is not excluded — hand edits
// were never serialized against API writes.
//
// Go has no reentrant mutex (deliberately), so re-entrancy is
// structural: fn receives a txStore view that writes through [writer]
// directly, skipping txMu. Calling a write on the OUTER store from inside
// fn deadlocks — use the view for everything.

// Tx implements store.Transactor. See the package notes above for the
// fsstore-specific (reduced) guarantees.
func (s *FSStore) Tx(_ context.Context, fn func(store.Store) error) error {
	s.txMu.Lock()
	defer s.txMu.Unlock()
	return fn(txStore{reads: s.reads, writer: s.writes})
}

// lockTx takes the Tx serialization lock and returns its release func,
// letting the exported write wrappers stay one-liners.
func (s *FSStore) lockTx() func() {
	s.txMu.Lock()
	return s.txMu.Unlock
}

// --- exported write API: serialize with any open Tx, then delegate ---

// CreateEntity implements store.EntityWriter.
// Returns store.ErrConflict if an entity with the same ID exists.
func (s *FSStore) CreateEntity(ctx context.Context, e *entity.Entity) error {
	defer s.lockTx()()
	return s.writes.CreateEntity(ctx, e)
}

// UpdateEntity implements store.EntityWriter.
// Returns store.ErrNotFound if the entity does not exist.
func (s *FSStore) UpdateEntity(ctx context.Context, e *entity.Entity) error {
	defer s.lockTx()()
	return s.writes.UpdateEntity(ctx, e)
}

// UpdateEntityIf implements store.EntityWriter's compare-and-swap write.
func (s *FSStore) UpdateEntityIf(
	ctx context.Context, e *entity.Entity, cond store.UpdateCondition,
) (store.EntityVersion, error) {
	defer s.lockTx()()
	return s.writes.UpdateEntityIf(ctx, e, cond)
}

// DeleteFamily implements store.EntityWriter.
// Returns store.ErrNotFound if no face of id exists.
func (s *FSStore) DeleteFamily(ctx context.Context, id string, cascade bool) (*store.DeleteResult, error) {
	defer s.lockTx()()
	return s.writes.DeleteFamily(ctx, id, cascade)
}

// DeleteFace implements store.EntityWriter.
// Returns store.ErrNotFound if that face does not exist.
func (s *FSStore) DeleteFace(ctx context.Context, ref entity.Ref) (*store.DeleteResult, error) {
	defer s.lockTx()()
	return s.writes.DeleteFace(ctx, ref)
}

// RenameFamily implements store.EntityWriter.
// Returns store.ErrNotFound if oldID is absent, store.ErrConflict if
// newID exists.
func (s *FSStore) RenameFamily(ctx context.Context, oldID, newID string) (*store.RenameResult, error) {
	defer s.lockTx()()
	return s.writes.RenameFamily(ctx, oldID, newID)
}

// ReplaceEntityFamily implements store.FamilyReplacer.
func (s *FSStore) ReplaceEntityFamily(ctx context.Context, id string, replacements []store.FamilyReplacement) error {
	defer s.lockTx()()
	return s.writes.ReplaceEntityFamily(ctx, id, replacements)
}

// CreateRelation implements store.RelationWriter.
func (s *FSStore) CreateRelation(
	ctx context.Context, k entity.RelationKey, data *store.RelationData,
) (*entity.Relation, error) {
	defer s.lockTx()()
	return s.writes.CreateRelation(ctx, k, data)
}

// UpdateRelation implements store.RelationWriter.
func (s *FSStore) UpdateRelation(
	ctx context.Context, k entity.RelationKey, data store.RelationData,
) (*entity.Relation, error) {
	defer s.lockTx()()
	return s.writes.UpdateRelation(ctx, k, data)
}

// DeleteRelation implements store.RelationWriter.
func (s *FSStore) DeleteRelation(ctx context.Context, k entity.RelationKey) error {
	defer s.lockTx()()
	return s.writes.DeleteRelation(ctx, k)
}

// AttachFamilyFile implements store.AttachmentManager.
func (s *FSStore) AttachFamilyFile(ctx context.Context, entityID, property, fileName string, r io.Reader) error {
	defer s.lockTx()()
	return s.writes.AttachFamilyFile(ctx, entityID, property, fileName, r)
}

// DeleteFamilyAttachment implements store.AttachmentManager.
func (s *FSStore) DeleteFamilyAttachment(ctx context.Context, entityID, property, fileName string) error {
	defer s.lockTx()()
	return s.writes.DeleteFamilyAttachment(ctx, entityID, property, fileName)
}

// --- transaction view ---

// txStore is the view a Tx callback receives: its writes come straight
// from [writer] and skip txMu, which the Tx already holds. A nested Tx
// joins the open transaction. It offers neither [store.Formatter], whose
// rewrite takes txMu, nor the schema reload and the watcher controls.
type txStore struct {
	reads
	writer
}

// interface check: the view must satisfy the full store.Store.
var _ store.Store = txStore{}

// Tx on the view joins the open transaction.
func (t txStore) Tx(_ context.Context, fn func(store.Store) error) error {
	return fn(t)
}
