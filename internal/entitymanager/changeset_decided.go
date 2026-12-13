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

// triggerWrites is what an apply and its relation triggers tell each other:
// whether the reviewer may write a created row, and which rows were written.
//
// Nil: accepted, for every other write. Nothing is decided or kept.
type triggerWrites struct {
	decided map[entity.Ref]error
	written map[entity.Ref]bool
}

// verdict returns the decision on row, and records it when it is a refusal.
func (t *triggerWrites) verdict(ctx context.Context, m *Manager, row *entity.Entity) (decided bool, err error) {
	if t == nil {
		return false, nil
	}
	err, decided = t.decided[row.Ref()]
	if denied, ok := errors.AsType[*acl.ForbiddenError](err); ok {
		m.deps.Audit.Record(deniedWriteRecord(ctx, denied.Decision, entityUpdateRequest(row.Type, row.Ref())))
	}
	return decided, err
}

func (t *triggerWrites) wrote(ref entity.Ref) {
	if t != nil {
		t.written[ref] = true
	}
}
