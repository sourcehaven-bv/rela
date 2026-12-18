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

// NewRows holds rows that the caller created and that no store has yet, as in a
// proposal. Both methods return the rows of entity id, one per face.
type NewRows interface {
	// Created returns the rows of an entity that is new itself.
	Created(id string) []*entity.Entity
	// CreatedFaces returns the rows that add a face to a stored entity.
	CreatedFaces(id string) []*entity.Entity
}

// CreatedRows is a [WriteLookup] that also finds the rows of [NewRows]. It
// answers for a stored face what the wrapped lookup answers. A new face of a
// stored entity shows only while the caller can read that entity, so that it
// does not tell a hidden entity from a deleted one.
type CreatedRows struct {
	stored WriteLookup
	rows   NewRows
}

// WithCreatedRows returns stored with rows added.
//
// Nil: rejected for both.
func WithCreatedRows(stored WriteLookup, rows NewRows) (CreatedRows, error) {
	if stored == nil || rows == nil {
		return CreatedRows{}, errors.New("visibility: WithCreatedRows: the lookup and the rows are required")
	}
	return CreatedRows{stored: stored, rows: rows}, nil
}

// created returns the stored family of id and the new rows of it that the
// caller may see.
func (c CreatedRows) created(ctx context.Context, id string) (fam Family, ok bool, rows []*entity.Entity, err error) {
	if fam, ok, err = c.stored.Family(ctx, id); err != nil {
		return Family{}, false, nil, err
	}
	rows = c.rows.Created(id)
	if ok {
		rows = slices.Concat(rows, c.rows.CreatedFaces(id))
	}
	return fam, ok, rows, nil
}

// WriteTarget is [ScriptReader.WriteTarget] over the stored and the new faces:
// a bare id of an entity with faces is ambiguous here too.
func (c CreatedRows) WriteTarget(ctx context.Context, addr string) (entity.Ref, error) {
	address, err := entity.ParseAddress(addr)
	if err != nil || len(c.rows.Created(address.ID()))+len(c.rows.CreatedFaces(address.ID())) == 0 {
		return c.stored.WriteTarget(ctx, addr)
	}
	fam, ok, err := c.Family(ctx, address.ID())
	if err != nil {
		return entity.Ref{}, err
	}
	if !ok {
		return c.stored.WriteTarget(ctx, addr)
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
	fam, ok, rows, err := c.created(ctx, id)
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
// Nil: returned when there is none, also for an invalid addr, and with an error.
func (c CreatedRows) Row(ctx context.Context, addr string) (*entity.Entity, error) {
	address, err := entity.ParseAddress(addr)
	if err != nil {
		return nil, nil //nolint:nilnil,nilerr // an invalid address names no row, as documented
	}
	if len(c.rows.Created(address.ID()))+len(c.rows.CreatedFaces(address.ID())) == 0 {
		return nil, nil //nolint:nilnil // no such row is an answer, as documented
	}
	ref, _ := writeAddress(address)
	_, _, rows, err := c.created(ctx, ref.ID)
	if err != nil {
		return nil, err
	}
	for _, row := range rows {
		if row.Ref() == ref {
			return row.Clone(), nil
		}
	}
	return nil, nil //nolint:nilnil // no such row is an answer, as documented
}
