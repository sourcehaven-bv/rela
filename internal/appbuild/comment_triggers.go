package appbuild

import (
	"context"
	"log/slog"
	"sync/atomic"

	"github.com/Sourcehaven-BV/rela/internal/autocascade"
	"github.com/Sourcehaven-BV/rela/internal/comments"
	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/flowcfg/triggers"
	"github.com/Sourcehaven-BV/rela/internal/store"
)

// commentTriggers runs the flows.yaml `commented` triggers after a comment
// is added. It is the comments service's [comments.AddedHook]. The service
// is built before the trigger engine, so the assembly binds the engine
// later; until then, and in an assembly without triggers, it does nothing.
//
// Only pile outputs run (the load refuses the rest), so a comment never
// writes the graph. The actor is the comment's author, the principal on
// ctx, so the author is never notified and is the pile item's actor.
type commentTriggers struct {
	deps atomic.Pointer[commentTriggerDeps]
}

type commentTriggerDeps struct {
	engine *triggers.Engine
	runner *autocascade.Runner
	st     store.Store
}

// bind sets the engine, runner and raw store of the assembly. A nil engine
// or runner leaves the hook doing nothing.
func (c *commentTriggers) bind(engine *triggers.Engine, runner *autocascade.Runner, st store.Store) {
	if engine == nil || runner == nil || st == nil {
		return
	}
	c.deps.Store(&commentTriggerDeps{engine: engine, runner: runner, st: st})
}

// CommentAdded reads the commented row from the raw store, an automation
// being system policy, and runs the triggers that watch comments on it.
// Every failure is logged; the comment is already stored. The pushes
// outlive a client that disconnects, as the comment does.
func (c *commentTriggers) CommentAdded(ctx context.Context, target comments.Target) {
	d := c.deps.Load()
	if d == nil || !d.engine.WatchesComments(target.Type) {
		return
	}
	ctx = context.WithoutCancel(ctx)
	ref := entity.Ref{ID: target.ID, Face: target.Face}
	row, err := d.st.GetEntity(ctx, ref)
	if err != nil {
		slog.WarnContext(ctx, "comment trigger: reading the commented entity failed",
			"entity", ref.String(), "error", err)
		return
	}
	res := d.engine.Process(ctx, triggers.Event{Type: triggers.EventCommentAdded, Entity: row, OldEntity: row})
	for _, msg := range res.AllMessages() {
		slog.WarnContext(ctx, "comment trigger warning", "entity", ref.String(), "warning", msg)
	}
	d.runner.Notify(ctx, row, res)
}
