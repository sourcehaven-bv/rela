package entitymanager

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"time"

	"github.com/Sourcehaven-BV/rela/internal/audit"
	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/flowcfg/transitions"
	"github.com/Sourcehaven-BV/rela/internal/flowcfg/triggers"
	"github.com/Sourcehaven-BV/rela/internal/metamodel"
	"github.com/Sourcehaven-BV/rela/internal/store"
)

// prepareWrites runs everything slow or external that the writes need: the hooks,
// the automations that set values, and the validation. The channel guards go
// last, because they may detach channels; undoDeletes puts those back.
func (a *applyRun) prepareWrites(ctx context.Context) error {
	for _, c := range a.creates {
		if err := a.prepareCreate(a.as(ctx, c.editedBy), c); err != nil {
			return c.wrap(err)
		}
	}
	for _, u := range a.updates {
		if err := a.prepareChange(a.as(ctx, u.editedBy), u); err != nil {
			return u.wrap(err)
		}
	}
	if err := a.prepareRelations(a.as(ctx, "")); err != nil {
		return err
	}
	for _, d := range a.deletes {
		dCtx := a.as(ctx, d.editedBy)
		d.prepared = func() context.Context { return dCtx }
		if d.owner != nil {
			continue
		}
		if err := d.run.guardDelete(dCtx); err != nil {
			a.undoDeletes(err) //nolint:contextcheck // each unit runs on the ctx it was prepared with
			return d.wrap(err)
		}
		d.guarded = true
	}
	return nil
}

func (a *applyRun) prepareCreate(ctx context.Context, c *applyCreate) error {
	if err := hookCreate(ctx, a.m, c.typ, &c.args); err != nil {
		return err
	}
	e, warnings, err := buildCandidateEntity(ctx, a.m.deps, c.typ, c.args)
	if err != nil {
		return err
	}
	if tErr := a.m.deps.Transitions.EnforceCreate(ctx, e); tErr != nil {
		return tErr
	}
	for _, name := range c.patch.MetaUnset {
		if _, still := e.Properties[name]; still {
			return refusePlan("a new %s always gets %s; set another value instead", c.typ, name)
		}
	}
	if watchesCreate(a.m.deps, c.typ) {
		if ctx, err = a.m.deps.TxHooks.CreateHook.PrepareCreate(ctx); err != nil {
			return err
		}
	}
	prepared := ctx
	c.prepared = func() context.Context { return prepared }
	a.done(OutcomeApplied, warnings, c.seqs...)
	return nil
}

func (a *applyRun) prepareChange(ctx context.Context, u *applyUpdate) error {
	u.work = &updateWork{
		m: a.m, old: u.stored, e: u.updated, rulesJudged: true,
		expectedVersion: string(store.VersionOf(u.stored)),
	}
	if err := u.work.compute(ctx, true); err != nil {
		return err
	}
	changesEdges := !a.relations.empty() || len(a.deletes) > 0
	err := u.work.enforce(ctx)
	if errors.Is(err, transitions.ErrPreconditionFailed) && changesEdges {
		err = nil
	}
	if err != nil {
		return err
	}
	u.judgeAgain = changesEdges
	if refErr := checkRowRefs(ctx, a.m, u.updated, u.stored); refErr != nil {
		return refErr
	}
	u.recheck = a.m.deps.FieldGate.WriteRecheck(ctx, u.stored, u.patch.Properties, u.patch.MetaUnset)
	if watchesUpdate(a.m.deps, u.typ) {
		if ctx, err = a.m.deps.TxHooks.UpdateHook.PrepareUpdate(ctx, u.stored, u.updated); err != nil {
			return err
		}
	}
	prepared := ctx
	u.prepared = func() context.Context { return prepared }
	a.done(OutcomeApplied, u.work.result.Warnings, u.seqs...)
	return nil
}

func (a *applyRun) prepareRelations(ctx context.Context) error {
	r := &a.relations
	ctx, err := r.rp.spendBudget(ctx)
	if err != nil {
		return err
	}
	r.prepared = func() context.Context { return ctx }
	r.lineage, err = lineageIDs(ctx, a.m.deps.RelationVersionRecorder, r.rp.removes)
	return err
}

// undoDeletes undoes the channel guards after err. A delete that stays, on a
// store that cannot roll back, is finished instead.
func (a *applyRun) undoDeletes(err error) {
	for _, d := range slices.Backward(a.deletes) {
		if !d.guarded {
			continue
		}
		ctx, cancel := afterwards(d.prepared())
		if d.stored && !store.TxRollsBack(a.m.deps.Store) {
			d.run.recordDelete(ctx)
		} else {
			d.run.undoDelete(ctx, err)
		}
		cancel()
		d.guarded = false
	}
}

// afterwards returns ctx for work that must be done although the request may
// have ended, with a time limit of its own.
func afterwards(ctx context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.WithoutCancel(ctx), applyFollowUpLimit)
}

// storeAll writes everything in one transaction and cancels it when it takes
// longer than [applyWriteLimit], since it holds up every other writer.
func (a *applyRun) storeAll(ctx context.Context, cancel context.CancelCauseFunc) error {
	timer := time.AfterFunc(applyWriteLimit, func() { cancel(errApplyLimit) })
	defer timer.Stop()
	scoped := withTxScope(a.as(ctx, ""), &txScope{commits: &commitList{}})
	var denied func()
	err := auditTx(scoped, a.m.deps, true, func(txCtx context.Context, view store.Store) error {
		w := &applyWrite{applyRun: a, scope: scopeOf(txCtx), view: view, recordDenial: &denied}
		return w.writeAll() //nolint:contextcheck // each unit runs on the ctx it was prepared with
	})
	if err == nil {
		return nil
	}
	if denied != nil {
		denied()
	}
	a.undoDeletes(err) //nolint:contextcheck // each unit runs on the ctx it was prepared with
	if store.TxRollsBack(a.m.deps.Store) {
		a.written = nil
	} else {
		a.runCommits() //nolint:contextcheck // each unit runs on the ctx it was prepared with
	}
	if cause := context.Cause(ctx); errors.Is(cause, errApplyLimit) {
		return cause
	}
	if isVersionConflict(err) || errors.Is(err, errClearAppeared) {
		return errApplyStale
	}
	return err
}

// runCommits runs the functions that hooks and triggers queued for after the
// commit, on the context each was prepared with.
func (a *applyRun) runCommits() {
	run := func(u *commitList, prepared func() context.Context) {
		if prepared == nil || len(u.fns) == 0 {
			return
		}
		ctx, cancel := afterwards(prepared())
		defer cancel()
		u.run(ctx)
	}
	for _, c := range a.creates {
		run(c.commits, c.prepared)
	}
	for _, u := range a.updates {
		run(u.commits, u.prepared)
	}
	run(a.relations.commits, a.relations.prepared)
}

// applyWrite is the transaction of one attempt.
type applyWrite struct {
	*applyRun

	scope *txScope
	view  store.Store
	// recordDenial receives a refusal to record after the transaction, so
	// that no other connection writes while this one holds the write lock.
	recordDenial *func()
}

// in returns prepared for use inside the transaction. Follow-ups queued on it
// go to commits.
func (w *applyWrite) in(prepared context.Context, commits *commitList) context.Context {
	scope := *w.scope
	scope.commits = commits
	return withTxScope(store.ContextWithTxView(prepared, w.view), &scope)
}

// writeAll compares everything that was judged with the transaction's state before
// the first write. Rules on several writes are checked before the writes they
// judge. From the relations on, the access rules read the transaction.
func (w *applyWrite) writeAll() error {
	if err := w.requireUnchanged(); err != nil {
		return err
	}
	if err := w.recheckFields(); err != nil {
		return err
	}
	if err := w.writeDeletes(); err != nil {
		return err
	}
	for _, c := range w.creates {
		if err := w.writeCreate(c); err != nil {
			return c.wrap(err)
		}
		w.written = append(w.written, c.seqs...)
	}
	if err := w.writeRelations(); err != nil {
		return err
	}
	for _, u := range w.updates {
		if err := w.writeUpdate(u); err != nil {
			return u.wrap(err)
		}
		w.written = append(w.written, u.seqs...)
	}
	if err := w.fireRelations(); err != nil {
		return err
	}
	ctx := w.in(w.relations.prepared(), w.relations.commits)
	if err := w.req.Record(ctx, w.view, w.outcomes()); err != nil {
		return fmt.Errorf("record the outcome: %w", err)
	}
	return nil
}

// requireUnchanged fails with [errApplyStale] when a row or relation that was
// judged is different now.
func (w *applyWrite) requireUnchanged() error {
	ctx := w.in(w.relations.prepared(), w.relations.commits)
	for _, d := range w.deletes {
		if err := d.requireSameTakes(ctx, w.m, w.view); err != nil {
			return d.wrap(err)
		}
	}
	for _, u := range w.updates {
		now, err := w.view.GetEntity(ctx, u.ref)
		if errors.Is(err, store.ErrNotFound) || (err == nil && store.VersionOf(now) != store.VersionOf(u.stored)) {
			return u.wrap(errApplyStale)
		}
		if err != nil {
			return err
		}
	}
	for id, typ := range w.relations.ends {
		family, err := lookupFamily(ctx, w.view, id)
		if errors.Is(err, store.ErrNotFound) || (err == nil && typ != "" && family.typ != typ) {
			return errApplyStale
		}
		if err != nil {
			return err
		}
	}
	for _, c := range w.relations.rp.creates {
		if _, err := w.view.GetRelation(ctx, c.Key); err == nil {
			return errApplyStale
		} else if !errors.Is(err, store.ErrNotFound) {
			return err
		}
	}
	return nil
}

func (w *applyWrite) writeDeletes() error {
	for _, d := range w.deletes {
		if d.owner == nil {
			if err := d.run.writeDelete(w.in(d.prepared(), d.commits), w.view); err != nil {
				return d.wrap(err)
			}
			d.stored = true
		}
		w.done(OutcomeApplied, nil, d.seqs...)
		w.written = append(w.written, d.seqs...)
	}
	return nil
}

// writeCreate stores the entity and then the values that its on-create
// automations set, as [Manager.CreateEntity] does, but both in one transaction.
func (w *applyWrite) writeCreate(c *applyCreate) error {
	ctx := w.in(c.prepared(), c.commits)
	deps := w.m.deps
	deps.Store = w.view
	e, warnings, err := createCoreOnce(ctx, deps, c.typ, c.args)
	if err != nil {
		return err
	}
	c.result = &entity.CreateResult{Entity: e, Warnings: warnings}
	if deps.Automations == nil {
		return nil
	}
	c.auto = deps.Automations.Process(ctx, triggers.Event{Type: triggers.EventEntityCreated, Entity: e})
	if c.auto.HasWrites() {
		c.result.Entity, err = writeAutomationProperties(ctx, deps, e, c.auto.Writes(), nil)
	}
	return err
}

// recheckFields asks the field gate again for what another writer can change,
// such as a flow run that started on the row.
func (w *applyWrite) recheckFields() error {
	for _, u := range w.updates {
		if u.recheck == nil {
			continue
		}
		if err := u.recheck(w.in(u.prepared(), u.commits)); err != nil {
			*w.recordDenial = func() { _ = recordFieldDenial(u.prepared(), w.m, u.stored, err) }
			return u.wrap(err)
		}
	}
	return nil
}

// writeRelations checks bounds, scopes, ownership and relation rules over all
// relations and updated rows together, and then writes the relations.
func (w *applyWrite) writeRelations() error {
	r := &w.relations
	ctx := w.in(r.prepared(), r.commits)
	updated := make([]string, len(w.updates))
	for i, u := range w.updates {
		updated[i] = u.ref.ID
	}
	if err := r.rp.check(ctx, w.view, updated...); err != nil {
		return err
	}
	if err := w.checkOwners(ctx); err != nil {
		return err
	}
	for _, u := range w.updates {
		if err := w.checkRules(ctx, u); err != nil {
			return u.wrap(err)
		}
	}
	var err error
	if r.deleted, err = r.rp.apply(store.ContextReadsView(ctx), w.view); err != nil {
		return err
	}
	for _, rel := range r.deleted {
		err := w.m.recordRelationAudit(w.relationCtx(ctx, rel), w.view, audit.OpDeleteRelation, rel, "deleted")
		if err != nil {
			return err
		}
	}
	for _, rel := range r.rp.rels {
		err := w.m.recordRelationAudit(w.relationCtx(ctx, rel), w.view, audit.OpCreateRelation, rel, "created")
		if err != nil {
			return err
		}
	}
	for _, seq := range r.seqOf {
		w.done(OutcomeApplied, nil, seq)
		w.written = append(w.written, seq)
	}
	return nil
}

// relationCtx adds the reviewer who edited rel's op to ctx.
func (w *applyWrite) relationCtx(ctx context.Context, rel *entity.Relation) context.Context {
	return w.as(ctx, w.relations.editedBy[rel.Identity()])
}

// checkOwners applies [CheckOwningEdge] to each relation to create, counting
// the ones created with it, so that two owners in one selection are refused
// before the first is written.
func (w *applyWrite) checkOwners(ctx context.Context) error {
	rp, meta := &w.relations.rp, w.m.deps.Meta
	for i, c := range rp.creates {
		err := checkOwningEdgeLeaving(ctx, meta, w.view, c.Key, rp.leaving)
		if err == nil && metamodel.IsOwning(meta, c.Key.Type) {
			err = clashingOwner(meta, c.Key, rp.creates[:i])
		}
		if err != nil {
			return &RelationCreateError{Key: c.Key, Err: err}
		}
	}
	return nil
}

func clashingOwner(meta *metamodel.Metamodel, key entity.RelationKey, pending []RelationCreate) error {
	for _, p := range pending {
		if !metamodel.IsOwning(meta, p.Key.Type) {
			continue
		}
		if p.Key.To == key.To || p.Key.To == key.From || p.Key.From == key.To {
			return owningConflict(key)
		}
	}
	return nil
}

// checkRules judges the relation rules of one updated row on its new values
// and the relations the selection leaves.
func (w *applyWrite) checkRules(ctx context.Context, u *applyUpdate) error {
	rules := w.m.deps.writeRules
	if !rules.HasRelationRules(u.typ) {
		return nil
	}
	stored := newStoredEdges(w.view, u.ref.ID)
	found, err := rules.CheckChange(ctx, u.stored, u.updated, stored, w.relations.rp.edgesAfter(u.ref.ID, stored))
	if err != nil {
		return fmt.Errorf("relation rule check: %w", err)
	}
	if len(found) > 0 {
		return newValidationError(found)
	}
	return nil
}

func (w *applyWrite) writeUpdate(u *applyUpdate) error {
	ctx := store.ContextReadsView(w.in(u.prepared(), u.commits))
	if u.judgeAgain {
		if err := u.work.enforce(ctx); err != nil {
			return err
		}
	}
	_, _, err := u.work.write(ctx, nil)
	return err
}

// fireRelations raises the relation events. An automation on a created source
// that the reviewer cannot read fails the apply; for a stored source the rows
// that cannot be read are left out, as on every relation write.
func (w *applyWrite) fireRelations() error {
	r := &w.relations
	ctx := store.ContextReadsView(w.in(r.prepared(), r.commits))
	for _, c := range r.rp.creates {
		if !watchesRelation(w.m.deps, triggers.EventRelationCreated, c.Key.Type) {
			continue
		}
		for _, created := range w.creates {
			if created.ref.ID != c.Key.From {
				continue
			}
			err := requireReadableRow(ctx, faceGateOf(w.m), c.Key.From, []*entity.Entity{created.result.Entity})
			if err != nil {
				return &RelationCreateError{Key: c.Key, Err: err}
			}
		}
	}
	return r.rp.fire(ctx, w.view, r.deleted)
}

// followUp runs what comes after the commit: versions, aliases, the cascades
// of the automations and the queued functions. Nothing here can undo the
// writes, so a failure is logged and shows as a code on the outcome.
func (a *applyRun) followUp() {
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
	a.runCommits()
}

// followRelations versions the relations at once. The periodic capture waits
// for a quiet moment, and a later write would replace the proposer by then.
func (a *applyRun) followRelations() {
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

func (a *applyRun) followCreate(c *applyCreate) {
	ctx, cancel := afterwards(c.prepared())
	defer cancel()
	recordVersion(ctx, a.m, VersionRecord{Op: store.VersionOpCreate}, c.result.Entity)
	recordCreate(ctx, a.m, c.result.Entity)
	err := syncRowRefs(ctx, a.m, c.result.Entity, nil)
	var failed []string
	if c.auto != nil {
		var cErr error
		c.result, cErr = cascadeCreate(ctx, a.m, c.result, c.auto)
		err = errors.Join(err, cErr)
		failed = c.result.AutomationErrors
	}
	a.followed(ctx, c.seqs, err, failed)
}

func (a *applyRun) followUpdate(u *applyUpdate) {
	ctx, cancel := afterwards(u.prepared())
	defer cancel()
	recordVersion(ctx, a.m, VersionRecord{Op: store.VersionOpUpdate}, u.updated)
	res, err := u.work.followUp(ctx)
	var failed []string
	if res != nil {
		failed = res.AutomationErrors
	}
	a.followed(ctx, u.seqs, err, failed)
}

// followed logs what failed after the commit and marks the ops.
func (a *applyRun) followed(ctx context.Context, seqs []int, err error, failed []string) {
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
