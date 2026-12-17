package proposer

import (
	"context"
	"errors"

	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/writemode"
)

// Mutations are the writes that [Switch] directs. [Writer] and
// [entitymanager.Manager] have them.
type Mutations interface {
	CreateEntity(ctx context.Context, e *entity.Entity, opts entity.CreateOptions) (*entity.CreateResult, error)
	UpdateEntity(ctx context.Context, e *entity.Entity) (*entity.UpdateResult, error)
	PatchEntity(ctx context.Context, id string, p entity.Patch) (*entity.UpdateResult, error)
	DeleteEntity(ctx context.Context, id string, cascade bool) (*entity.DeleteResult, error)
	DeleteEntityFace(ctx context.Context, id string, face entity.Face, cascade bool) (*entity.DeleteResult, error)
	RenameEntity(ctx context.Context, oldID, newID string, opts entity.RenameOptions) (*entity.RenameResult, error)
	CreateRelation(ctx context.Context, key entity.RelationKey, opts entity.RelationOptions) (*entity.Relation, error)
	DeleteRelation(ctx context.Context, key entity.RelationKey) error
}

// Switch sends each write to the live writer or to the proposing one, by the
// write mode on its ctx. Any mode but [writemode.Live] proposes.
type Switch struct{ live, proposing Mutations }

// NewSwitch returns a Switch.
//
// Nil: rejected for both.
func NewSwitch(live, proposing Mutations) (*Switch, error) {
	switch {
	case live == nil:
		return nil, errors.New("proposer: NewSwitch: live is required")
	case proposing == nil:
		return nil, errors.New("proposer: NewSwitch: proposing is required")
	}
	return &Switch{live: live, proposing: proposing}, nil
}

func (s *Switch) pick(ctx context.Context) Mutations {
	if writemode.From(ctx) == writemode.Live {
		return s.live
	}
	return s.proposing
}

// CreateEntity creates an entity or proposes it.
func (s *Switch) CreateEntity(
	ctx context.Context, e *entity.Entity, opts entity.CreateOptions,
) (*entity.CreateResult, error) {
	return s.pick(ctx).CreateEntity(ctx, e, opts)
}

// UpdateEntity replaces an entity; the proposing writer refuses it.
func (s *Switch) UpdateEntity(ctx context.Context, e *entity.Entity) (*entity.UpdateResult, error) {
	return s.pick(ctx).UpdateEntity(ctx, e)
}

// PatchEntity changes an entity or proposes the change.
func (s *Switch) PatchEntity(ctx context.Context, id string, p entity.Patch) (*entity.UpdateResult, error) {
	return s.pick(ctx).PatchEntity(ctx, id, p)
}

// DeleteEntity deletes an entity or proposes to.
func (s *Switch) DeleteEntity(ctx context.Context, id string, cascade bool) (*entity.DeleteResult, error) {
	return s.pick(ctx).DeleteEntity(ctx, id, cascade)
}

// DeleteEntityFace deletes one face of an entity or proposes to.
func (s *Switch) DeleteEntityFace(
	ctx context.Context, id string, face entity.Face, cascade bool,
) (*entity.DeleteResult, error) {
	return s.pick(ctx).DeleteEntityFace(ctx, id, face, cascade)
}

// RenameEntity renames an entity; the proposing writer refuses it.
func (s *Switch) RenameEntity(
	ctx context.Context, oldID, newID string, opts entity.RenameOptions,
) (*entity.RenameResult, error) {
	return s.pick(ctx).RenameEntity(ctx, oldID, newID, opts)
}

// CreateRelation creates a relation or proposes it.
func (s *Switch) CreateRelation(
	ctx context.Context, key entity.RelationKey, opts entity.RelationOptions,
) (*entity.Relation, error) {
	return s.pick(ctx).CreateRelation(ctx, key, opts)
}

// DeleteRelation deletes a relation or proposes to.
func (s *Switch) DeleteRelation(ctx context.Context, key entity.RelationKey) error {
	return s.pick(ctx).DeleteRelation(ctx, key)
}
