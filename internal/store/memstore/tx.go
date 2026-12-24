package memstore

import (
	"context"
	"io"

	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/store"
)

// Tx and the txMu write serialization (store.Transactor, DEC-8UIL0).
//
// Same shape and same reduced guarantees as fsstore (see fsstore/tx.go):
// Tx holds txMu across the callback for mutual exclusion with ordinary
// writers; no rollback; events/observer notifications emitted inline per
// write. fn receives a txStore view, which writes through [writer] and so
// skips txMu — writes on the outer store from inside fn deadlock.

// Tx implements store.Transactor with mutual exclusion only (no
// rollback; events emitted inline).
func (m *MemStore) Tx(_ context.Context, fn func(store.Store) error) error {
	m.txMu.Lock()
	defer m.txMu.Unlock()
	return fn(txStore{reads: m.reads, writer: m.writes})
}

// lockTx takes the Tx serialization lock and returns its release func,
// letting the exported write wrappers stay one-liners.
func (m *MemStore) lockTx() func() {
	m.txMu.Lock()
	return m.txMu.Unlock
}

// --- exported write API: serialize with any open Tx, then delegate ---

// CreateEntity implements store.EntityWriter.
// Returns store.ErrConflict if an entity with the same ID exists.
func (m *MemStore) CreateEntity(ctx context.Context, e *entity.Entity) error {
	defer m.lockTx()()
	return m.writes.CreateEntity(ctx, e)
}

// UpdateEntity implements store.EntityWriter.
// Returns store.ErrNotFound if the entity does not exist.
func (m *MemStore) UpdateEntity(ctx context.Context, e *entity.Entity) error {
	defer m.lockTx()()
	return m.writes.UpdateEntity(ctx, e)
}

// UpdateEntityIf implements store.EntityWriter's compare-and-swap write.
func (m *MemStore) UpdateEntityIf(
	ctx context.Context, e *entity.Entity, cond store.UpdateCondition,
) (store.EntityVersion, error) {
	defer m.lockTx()()
	return m.writes.UpdateEntityIf(ctx, e, cond)
}

// DeleteFamily implements store.EntityWriter.
// Returns store.ErrNotFound if no face of id exists.
func (m *MemStore) DeleteFamily(ctx context.Context, id string, cascade bool) (*store.DeleteResult, error) {
	defer m.lockTx()()
	return m.writes.DeleteFamily(ctx, id, cascade)
}

// DeleteFace implements store.EntityWriter.
// Returns store.ErrNotFound if that face does not exist.
func (m *MemStore) DeleteFace(ctx context.Context, ref entity.Ref) (*store.DeleteResult, error) {
	defer m.lockTx()()
	return m.writes.DeleteFace(ctx, ref)
}

// RenameFamily implements store.EntityWriter.
// Returns store.ErrNotFound if oldID is absent, store.ErrConflict if
// newID exists.
func (m *MemStore) RenameFamily(ctx context.Context, oldID, newID string) (*store.RenameResult, error) {
	defer m.lockTx()()
	return m.writes.RenameFamily(ctx, oldID, newID)
}

// ReplaceEntityFamily implements store.FamilyReplacer.
func (m *MemStore) ReplaceEntityFamily(ctx context.Context, id string, replacements []store.FamilyReplacement) error {
	defer m.lockTx()()
	return m.writes.ReplaceEntityFamily(ctx, id, replacements)
}

// CreateRelation implements store.RelationWriter.
func (m *MemStore) CreateRelation(
	ctx context.Context, k entity.RelationKey, data *store.RelationData,
) (*entity.Relation, error) {
	defer m.lockTx()()
	return m.writes.CreateRelation(ctx, k, data)
}

// UpdateRelation implements store.RelationWriter.
func (m *MemStore) UpdateRelation(
	ctx context.Context, k entity.RelationKey, data store.RelationData,
) (*entity.Relation, error) {
	defer m.lockTx()()
	return m.writes.UpdateRelation(ctx, k, data)
}

// DeleteRelation implements store.RelationWriter.
func (m *MemStore) DeleteRelation(ctx context.Context, k entity.RelationKey) error {
	defer m.lockTx()()
	return m.writes.DeleteRelation(ctx, k)
}

// AttachFamilyFile implements store.AttachmentManager.
func (m *MemStore) AttachFamilyFile(ctx context.Context, entityID, property, fileName string, r io.Reader) error {
	defer m.lockTx()()
	return m.writes.AttachFamilyFile(ctx, entityID, property, fileName, r)
}

// DeleteFamilyAttachment implements store.AttachmentManager.
func (m *MemStore) DeleteFamilyAttachment(ctx context.Context, entityID, property, fileName string) error {
	defer m.lockTx()()
	return m.writes.DeleteFamilyAttachment(ctx, entityID, property, fileName)
}

// --- transaction view ---

// txStore is the view a Tx callback receives: its writes come straight
// from [writer] and skip txMu, which the Tx already holds. A nested Tx
// joins the open transaction.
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
