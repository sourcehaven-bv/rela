package entitymanager

import (
	"context"
	"errors"
	"fmt"
	"maps"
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
		if err := a.prepareChange(credit(ctx, a.req.Proposer, u.editedBy, u.resolvedBy), u); err != nil {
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
	if refErr := checkRowRefs(ctx, a.m, u.updated, u.stored, nil); refErr != nil {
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
	r.lineage, err = lineageIDs(ctx, a.m.deps.Observers.RelationVersions, r.rp.removes)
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
	finished := false
	defer func() { //nolint:contextcheck // each unit runs on the ctx it was prepared with
		if !finished {
			a.undoDeletes(errApplyPanic)
		}
	}()
	timer := time.AfterFunc(applyWriteLimit, func() { cancel(errApplyLimit) })
	defer timer.Stop()
	scoped := withTxScope(a.as(ctx, ""), &txScope{commits: &commitList{}})
	var denied func()
	err := auditTx(scoped, a.m.deps, true, func(txCtx context.Context, view store.Store) error {
		scope := *scopeOf(txCtx)
		scope.triggers = &triggerWrites{decided: map[entity.Ref]triggerRights{}, written: map[entity.Ref]bool{}}
		w := &applyWrite{applyRun: a, scope: &scope, view: view, recordDenial: &denied}
		return w.writeAll() //nolint:contextcheck // each unit runs on the ctx it was prepared with
	})
	finished = true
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
	if err := w.readFinal(ctx); err != nil {
		return err
	}
	if err := w.req.Record(ctx, w.view, w.outcomes()); err != nil {
		return fmt.Errorf("record the outcome: %w", err)
	}
	return nil
}

// requireUnchanged fails with [errApplyStale] when a row or relation that was
// judged is different now. That includes the stored source rows that the
// relation rules judged, and the rows a resolution left unwritten.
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
	if err := sameVersions(ctx, w.view, w.resolved); err != nil {
		return err
	}
	return w.requireSameRelations(ctx)
}

// sameVersions fails with [errApplyStale] when a row of versions is gone or
// has another version in view.
func sameVersions(ctx context.Context, view store.Store, versions map[entity.Ref]store.EntityVersion) error {
	for ref, version := range versions {
		now, err := view.GetEntity(ctx, ref)
		if errors.Is(err, store.ErrNotFound) || (err == nil && store.VersionOf(now) != version) {
			return errApplyStale
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// requireSameRelations is [applyWrite.requireUnchanged] for the relations,
// their ends and the source rows that the relation rules judged.
func (w *applyWrite) requireSameRelations(ctx context.Context) error {
	if err := sameVersions(ctx, w.view, w.relations.sources); err != nil {
		return err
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
	for _, key := range w.relations.rp.removes {
		if _, err := w.view.GetRelation(ctx, key); errors.Is(err, store.ErrNotFound) {
			return errApplyStale
		} else if err != nil {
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
	if deps.Automation.Engine != nil {
		c.auto = deps.Automation.Engine.Process(
			store.ContextReadsView(ctx), triggers.Event{Type: triggers.EventEntityCreated, Entity: e})
		if c.auto.HasWrites() {
			if err := writeCreateAutomation(ctx, deps, c.result, c.auto); err != nil {
				return err
			}
		}
	}
	w.done(OutcomeApplied, c.result.Warnings, c.seqs...)
	return nil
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
	w.judgeTriggers(ctx)
	var err error
	if r.deleted, err = r.rp.apply(store.ContextReadsView(ctx), w.view); err != nil {
		return err
	}
	if err := r.rp.audit(ctx, w.view, r.deleted); err != nil {
		return err
	}
	for key, seq := range r.seqOf {
		var warnings []entity.Warning
		if w.m.deps.scopes.clears(key.Type) {
			warnings = []entity.Warning{{Code: warningClearsHidden, Detail: hiddenClears}}
		}
		w.done(OutcomeApplied, warnings, seq)
		w.written = append(w.written, seq)
	}
	return nil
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
	_, _, err := u.work.saveUpdate(ctx, nil)
	return err
}

// fireRelations raises the relation events. No relation of the selection grants
// the right that its own trigger needs: [triggerWrites] judges a stored row on
// the state from before the transaction, and [applyWrite.judgeTriggers]
// decided on the created rows.
func (w *applyWrite) fireRelations() error {
	r := &w.relations
	fire := func(ev triggers.EventType, rel *entity.Relation) error {
		seq, selected := r.seqOf[rel.Identity()]
		if !selected || !watchesRelation(w.m.deps, ev, rel.Type) {
			return nil
		}
		ctx := r.rp.attribute(w.in(r.prepared(), r.commits), rel.Identity())
		if err := fireRelationEvent(ctx, w.m, w.view, ev, rel); err != nil {
			return &unitError{seqs: []int{seq}, err: err}
		}
		return nil
	}
	for _, rel := range r.deleted {
		if err := fire(triggers.EventRelationRemoved, rel); err != nil {
			return err
		}
	}
	for _, rel := range r.rp.rels {
		if err := fire(triggers.EventRelationCreated, rel); err != nil {
			return err
		}
	}
	return nil
}

// judgeTriggers decides, before the relations are written, whether the reviewer
// may read and update each created row, for the triggers of the relations.
func (w *applyWrite) judgeTriggers(ctx context.Context) {
	ctx = withTxScope(store.ContextReadsView(ctx), noScope)
	deps := w.m.deps
	deps.Audit = audit.Nop{}
	quiet := &Manager{deps: deps, fieldGate: w.m.fieldGate}
	for _, c := range w.creates {
		row := c.result.Entity
		if !w.firesFor(row.Ref()) {
			continue
		}
		rights := triggerRights{
			read: requireReadableRow(ctx, faceGateOf(quiet), row.ID, []*entity.Entity{row}),
		}
		if rights.write = rights.read; rights.read == nil {
			rights.write = quiet.authorizeAndAudit(ctx, entityUpdateRequest(row.Type, row.Ref()))
		}
		w.scope.triggers.decided[row.Ref()] = rights
	}
}

// firesFor reports whether a relation of the selection has a trigger that may
// run for the created row ref.
func (w *applyWrite) firesFor(ref entity.Ref) bool {
	for key := range w.relations.seqOf {
		if key.From == ref.ID && (key.FromFace == "" || key.FromFace == ref.Face) &&
			(watchesRelation(w.m.deps, triggers.EventRelationCreated, key.Type) ||
				watchesRelation(w.m.deps, triggers.EventRelationRemoved, key.Type)) {

			return true
		}
	}
	return false
}

// readFinal reads every row the transaction wrote, for its version.
func (w *applyWrite) readFinal(ctx context.Context) error {
	refs := maps.Clone(w.scope.triggers.written)
	for _, c := range w.creates {
		refs[c.ref] = true
	}
	for _, u := range w.updates {
		refs[u.ref] = true
	}
	w.final = make(map[entity.Ref]*entity.Entity, len(refs))
	for ref := range refs {
		e, err := w.view.GetEntity(ctx, ref)
		if err != nil {
			return fmt.Errorf("read %s after its write: %w", entity.FormatStateRef(ref.ID, ref.Face), err)
		}
		w.final[ref] = e
	}
	return nil
}
