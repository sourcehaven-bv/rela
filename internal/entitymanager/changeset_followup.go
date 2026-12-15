package entitymanager

import (
	"cmp"
	"context"
	"errors"
	"log/slog"
	"maps"
	"slices"

	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/store"
)

// applyFollowUp is the last step of an apply, after the commit.
type applyFollowUp struct{ *applyRun }

// run does what comes after the commit: versions, aliases, the cascades
// of the automations and the queued functions. Nothing here can undo the
// writes, so a failure is logged and shows as a code on the outcome.
func (a *applyFollowUp) run() {
	a.followRelations()
	for _, d := range a.deletes {
		if d.owner == nil {
			ctx, cancel := afterwards(d.prepared())
			d.run.recordDelete(ctx)
			cancel()
		}
	}
	for _, c := range a.creates {
		a.followCreate(c)
	}
	for _, u := range a.updates {
		a.followUpdate(u)
	}
	a.followTriggers()
	a.runCommits()
}

// followTriggers versions the rows that only a relation trigger changed.
func (a *applyFollowUp) followTriggers() {
	ctx, cancel := afterwards(a.relations.prepared())
	defer cancel()
	for _, ref := range slices.SortedFunc(maps.Keys(a.final), func(x, y entity.Ref) int {
		return cmp.Or(cmp.Compare(x.ID, y.ID), cmp.Compare(x.Face, y.Face))
	}) {
		a.version(ctx, store.VersionOpUpdate, ref)
	}
}

// followRelations versions the relations at once. The periodic capture waits
// for a quiet moment, and a later write would replace the proposer by then.
func (a *applyFollowUp) followRelations() {
	r := &a.relations
	ctx, cancel := afterwards(r.prepared())
	defer cancel()
	for _, rel := range r.deleted {
		a.m.recordRelationVersion(ctx, store.VersionOpDelete, rel, r.lineage[rel.Identity()], "", "", "")
	}
	r.rp.scope.version(ctx, a.m)
	for _, rel := range r.rp.rels {
		a.m.recordRelationVersion(ctx, store.VersionOpCreate, rel, 0, "", "", "")
	}
}

func (a *applyFollowUp) followCreate(c *applyCreate) {
	ctx, cancel := afterwards(c.prepared())
	defer cancel()
	a.version(ctx, store.VersionOpCreate, c.ref)
	recordCreate(ctx, a.m, c.result.Entity)
	err := syncRowRefs(ctx, a.m, c.result.Entity, nil)
	var failed []string
	if c.auto != nil {
		var cErr error
		c.result, cErr = cascadeCreate(ctx, a.m, c.result, c.auto)
		err = errors.Join(err, cErr)
		failed = c.result.AutomationErrors
	}
	a.warned(c.seqs, c.result.AutomationWarnings)
	a.followed(ctx, c.seqs, err, failed)
}

func (a *applyFollowUp) followUpdate(u *applyUpdate) {
	ctx, cancel := afterwards(u.prepared())
	defer cancel()
	a.version(ctx, store.VersionOpUpdate, u.ref)
	res, err := u.work.followUp(ctx)
	var failed []string
	if res != nil {
		failed = res.AutomationErrors
		a.warned(u.seqs, res.AutomationWarnings)
	}
	a.followed(ctx, u.seqs, err, failed)
}

// version records the version of the row at ref as the transaction left it.
func (a *applyFollowUp) version(ctx context.Context, op store.VersionOp, ref entity.Ref) {
	if e, ok := a.final[ref]; ok {
		recordVersion(ctx, a.m, store.VersionInput{Op: op}, e)
		delete(a.final, ref)
	}
}

func (a *applyRun) warned(seqs []int, warnings []string) {
	for _, seq := range seqs {
		if o, ok := a.outcome[seq]; ok {
			o.AutomationWarnings = warnings
		}
	}
}

// followed logs what failed after the commit and marks the ops.
func (a *applyFollowUp) followed(ctx context.Context, seqs []int, err error, failed []string) {
	if err == nil && len(failed) == 0 {
		return
	}
	slog.WarnContext(ctx, "entitymanager: a step after applying changes failed",
		"changeset", a.req.Proposer.Changeset, "changes", seqs, "error", err, "automation", failed)
	for _, seq := range seqs {
		if o, ok := a.outcome[seq]; ok {
			o.FollowUp = FollowUpFailed
		}
	}
}
