package entitymanager

import (
	"context"
	"errors"

	"github.com/Sourcehaven-BV/rela/internal/acl"
	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/flowcfg/transitions"
	"github.com/Sourcehaven-BV/rela/internal/store"
)

// judgedGuard answers whether the reviewer holds a transition's permission in
// the state from before the apply, however often it is asked. So a relation in
// the selection neither grants nor removes a permission that the selection
// needs. The `when:` condition of a transition does see the selection.
type judgedGuard struct {
	inner transitions.PermissionGuard
	held  map[[2]string]bool
}

// HoldsPermission implements [transitions.PermissionGuard].
func (g *judgedGuard) HoldsPermission(ctx context.Context, subjectID, permission string) bool {
	key := [2]string{subjectID, permission}
	held, asked := g.held[key]
	if !asked {
		held = g.inner.HoldsPermission(store.ContextReadsOuter(ctx), subjectID, permission)
		g.held[key] = held
	}
	return held
}

// triggerRights are the refusals, if any, of the reviewer's read and update of
// one created row.
type triggerRights struct{ read, write error }

// triggerWrites is what an apply and its relation triggers tell each other:
// what the reviewer may do with each row that the transaction created, and
// which rows the triggers wrote. The other rows are judged on the state from
// before the transaction, also when the selection created another face of the
// same entity.
//
// Nil: accepted, for every other write. Nothing is decided or kept.
type triggerWrites struct {
	decided map[entity.Ref]triggerRights
	written map[entity.Ref]bool
}

// on returns the ctx for the trigger of ref: it reads the open transaction
// for a created row only.
func (t *triggerWrites) on(ctx context.Context, ref entity.Ref) context.Context {
	if t == nil {
		return ctx
	}
	if _, created := t.decided[ref]; created {
		return store.ContextReadsView(ctx)
	}
	return store.ContextReadsOuter(ctx)
}

// readable is [readableRows]. A created row that the reviewer may not read
// fails, since a silent skip would lose the effect of its trigger.
func (t *triggerWrites) readable(
	ctx context.Context, gate faceReadGate, rows []*entity.Entity,
) ([]*entity.Entity, error) {
	if t == nil {
		return readableRows(ctx, gate, rows)
	}
	var stored, out []*entity.Entity
	for _, row := range rows {
		rights, created := t.decided[row.Ref()]
		switch {
		case !created:
			stored = append(stored, row)
		case rights.read != nil:
			return nil, rights.read
		default:
			out = append(out, row)
		}
	}
	stored, err := readableRows(store.ContextReadsOuter(ctx), gate, stored)
	return append(out, stored...), err
}

// verdict returns the decision on a created row, and records a refusal.
func (t *triggerWrites) verdict(ctx context.Context, m *Manager, row *entity.Entity) (decided bool, err error) {
	if t == nil {
		return false, nil
	}
	rights, decided := t.decided[row.Ref()]
	if denied, ok := errors.AsType[*acl.ForbiddenError](rights.write); ok {
		m.deps.Audit.Record(deniedWriteRecord(ctx, denied.Decision, entityUpdateRequest(row.Type, row.Ref())))
	}
	return decided, rights.write
}

func (t *triggerWrites) wrote(ref entity.Ref) {
	if t != nil {
		t.written[ref] = true
	}
}
