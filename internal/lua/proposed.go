package lua

import (
	"context"
	"errors"

	lua "github.com/yuin/gopher-lua"

	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/store"
	"github.com/Sourcehaven-BV/rela/internal/visibility"
)

// ProposedRows is what a script proposed so far, which no store has yet.
// The session of package proposer implements it.
type ProposedRows interface {
	// Created returns the rows of entity id that the script creates, one per
	// face, with its later changes.
	Created(id string) []*entity.Entity
	// Overlay returns a copy of row, as the script may read it, with the
	// changes the script makes to it. It shows no withheld value.
	Overlay(row *entity.Entity) *entity.Entity
}

// writeReader is the reader that the graph write bindings look their
// entities up with. When the script proposes, it also finds what the script
// proposed itself. The read bindings do not use it: they show the graph.
func writeReader(r *Runtime, ls *lua.LState, binding string) (EntityReader, bool) {
	rd, ok := r.reader(ls, binding)
	if !ok {
		return nil, false
	}
	return withProposed(rd, r.deps.Proposed), true
}

// withProposed adds rows to rd.
//
// Nil: accepted for both; rd is then returned as it is.
func withProposed(rd EntityReader, rows ProposedRows) EntityReader {
	lookup, ok := rd.(visibility.WriteLookup)
	if rows == nil || !ok {
		return rd
	}
	created, err := visibility.WithCreatedRows(lookup, rows.Created)
	if err != nil { // coverage-ignore: both arguments are set
		return rd
	}
	return proposedReader{EntityReader: rd, CreatedRows: created, rows: rows}
}

// proposedReader is an [EntityReader] over the graph with the changes of the
// script on top, for addressed reads and for write lookups.
type proposedReader struct {
	EntityReader
	visibility.CreatedRows

	rows ProposedRows
}

// GetAddress returns the stored row with the script's changes, or the row that
// the script creates.
func (p proposedReader) GetAddress(ctx context.Context, addr string) (*entity.Entity, error) {
	e, err := p.EntityReader.GetAddress(ctx, addr)
	if err == nil {
		return p.rows.Overlay(e), nil
	}
	if row := p.Row(addr); row != nil && errors.Is(err, store.ErrNotFound) {
		return row, nil
	}
	return nil, err
}
