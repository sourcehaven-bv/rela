package visibility

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/store"
)

// WriteLookup resolves the entity that a write names, for one principal.
// [ScriptReader] and [UnrestrictedReader] have it.
type WriteLookup interface {
	WriteTarget(ctx context.Context, addr string) (entity.Ref, error)
	Family(ctx context.Context, id string) (Family, bool, error)
}

// CreatedRows is a [WriteLookup] that also finds the rows the caller created
// but that no store holds yet, as in a proposal. It answers for a stored face
// what the wrapped lookup answers, and adds only rows of the caller.
type CreatedRows struct {
	stored  WriteLookup
	created func(id string) []*entity.Entity
}

// WithCreatedRows returns stored with the rows of created added. created
// returns the new rows of one entity, one per face.
//
// Nil: rejected for both.
func WithCreatedRows(stored WriteLookup, created func(id string) []*entity.Entity) (CreatedRows, error) {
	if stored == nil || created == nil {
		return CreatedRows{}, errors.New("visibility: WithCreatedRows: the lookup and the rows are required")
	}
	return CreatedRows{stored: stored, created: created}, nil
}

// WriteTarget is [ScriptReader.WriteTarget] over the stored and the new faces:
// a bare id of an entity with faces is ambiguous here too.
func (c CreatedRows) WriteTarget(ctx context.Context, addr string) (entity.Ref, error) {
	address, err := entity.ParseAddress(addr)
	if err != nil || len(c.created(address.ID())) == 0 {
		return c.stored.WriteTarget(ctx, addr)
	}
	fam, _, err := c.Family(ctx, address.ID())
	if err != nil {
		return entity.Ref{}, err
	}
	ref, ok, err := pickWriteFace(address, fam)
	if err != nil {
		return entity.Ref{}, err
	}
	if !ok {
		return entity.Ref{}, fmt.Errorf("%w: entity %s", store.ErrNotFound, addr)
	}
	return ref, nil
}

// Family returns the readable stored faces of id, then the new ones.
func (c CreatedRows) Family(ctx context.Context, id string) (Family, bool, error) {
	fam, ok, err := c.stored.Family(ctx, id)
	rows := c.created(id)
	if err != nil || len(rows) == 0 {
		return fam, ok, err
	}
	out := Family{ID: id, Type: rows[0].Type, Faces: slices.Clone(fam.Faces)}
	for _, row := range rows {
		if !slices.Contains(out.Faces, row.Face) {
			out.Faces = append(out.Faces, row.Face)
		}
	}
	return out, true, nil
}

// Row returns a copy of the new row that a write to addr would name. A stored
// row is not looked for.
//
// Nil: returned when there is none, also for an invalid addr.
func (c CreatedRows) Row(addr string) *entity.Entity {
	address, err := entity.ParseAddress(addr)
	if err != nil {
		return nil
	}
	ref, _ := writeAddress(address)
	for _, row := range c.created(ref.ID) {
		if row.Ref() == ref {
			return row.Clone()
		}
	}
	return nil
}
