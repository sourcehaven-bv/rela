package entitymanager

import (
	"context"
	"errors"
	"io"

	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/store"
)

// errPlanWrites reports a write by the code that plans a changeset op. It is
// a bug in this package.
var errPlanWrites = errors.New("entitymanager: planning a changeset op must not write")

// planStore reads from the wrapped store and refuses every write. Planning
// runs on it, so a check that starts to write fails instead of changing data.
type planStore struct{ store.Store }

// planSoftDeleteStore is a planStore over a store with soft deletes, whose
// marks the id and unique checks read.
type planSoftDeleteStore struct {
	planStore

	marks store.SoftDeleteProvider
}

// SoftDelete implements [store.SoftDeleteProvider] for reading marks only.
func (s planSoftDeleteStore) SoftDelete() store.SoftDeleter { return planMarks{s.marks.SoftDelete()} }

type planMarks struct{ store.SoftDeleter }

func (planMarks) MarkDeleted(context.Context, string, string) (*store.DeleteResult, error) {
	return nil, errPlanWrites
}

func (planMarks) Unmark(context.Context, string) (*store.DeleteResult, error) {
	return nil, errPlanWrites
}

func (planMarks) PurgeMarked(context.Context, string) (*store.DeleteResult, error) {
	return nil, errPlanWrites
}

func newPlanStore(st store.Store) store.Store {
	if sd, ok := st.(store.SoftDeleteProvider); ok {
		return planSoftDeleteStore{planStore: planStore{st}, marks: sd}
	}
	return planStore{st}
}

func (planStore) CreateEntity(context.Context, *entity.Entity) error { return errPlanWrites }

func (planStore) UpdateEntity(context.Context, *entity.Entity) error { return errPlanWrites }

func (planStore) UpdateEntityIf(
	context.Context, *entity.Entity, store.UpdateCondition,
) (store.EntityVersion, error) {
	return "", errPlanWrites
}

func (planStore) DeleteFamily(context.Context, string, bool) (*store.DeleteResult, error) {
	return nil, errPlanWrites
}

func (planStore) DeleteFace(context.Context, entity.Ref) (*store.DeleteResult, error) {
	return nil, errPlanWrites
}

func (planStore) RenameFamily(context.Context, string, string) (*store.RenameResult, error) {
	return nil, errPlanWrites
}

func (planStore) CreateRelation(
	context.Context, entity.RelationKey, *store.RelationData,
) (*entity.Relation, error) {
	return nil, errPlanWrites
}

func (planStore) UpdateRelation(
	context.Context, entity.RelationKey, store.RelationData,
) (*entity.Relation, error) {
	return nil, errPlanWrites
}

func (planStore) DeleteRelation(context.Context, entity.RelationKey) error { return errPlanWrites }

func (planStore) AttachFamilyFile(context.Context, string, string, string, io.Reader) error {
	return errPlanWrites
}

func (planStore) DeleteFamilyAttachment(context.Context, string, string, string) error {
	return errPlanWrites
}

func (planStore) Tx(context.Context, func(store.Store) error) error { return errPlanWrites }
