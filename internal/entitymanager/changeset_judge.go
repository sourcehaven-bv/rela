package entitymanager

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"

	"github.com/Sourcehaven-BV/rela/internal/acl"
	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/flowcfg/transitions"
	"github.com/Sourcehaven-BV/rela/internal/flowcfg/triggers"
	"github.com/Sourcehaven-BV/rela/internal/metamodel"
	"github.com/Sourcehaven-BV/rela/internal/store"
)

// applyCreate is one selected create with the selected patches of its row.
type applyCreate struct {
	*foldedRow

	args createCoreOpts
	// candidate is the entity before any hook, for the checks of relations.
	candidate *entity.Entity
	prepared  func() context.Context
	result    *entity.CreateResult
	// auto holds what the on-create automations ask for. Nil: there are none.
	auto *triggers.Result
}

// applyUpdate is the selected patches of one stored row.
type applyUpdate struct {
	*foldedRow

	stored, updated *entity.Entity
	work            *updateWork
	// judgeAgain reports that the transition has to be judged on the
	// relations the selection leaves.
	judgeAgain bool
	recheck    func(context.Context) error
	prepared   func() context.Context
}

// applyRelations is the selected relates and unrelates. They are checked
// together, because a bound or a rule counts all of them.
type applyRelations struct {
	rp       relationReplace
	seqOf    map[entity.RelationKey]int
	editedBy map[entity.RelationKey]string
	// ends are the stored ends of the relations to create, with their type.
	ends map[string]string
	// sources are the stored source rows that the relation rules judged and
	// the selection does not write, with the version they were judged on.
	sources  map[entity.Ref]store.EntityVersion
	lineage  map[entity.RelationKey]int64
	deleted  []*entity.Relation
	commits  *commitList
	prepared func() context.Context
}

func (r *applyRelations) empty() bool { return len(r.rp.creates)+len(r.rp.removes) == 0 }

// judge runs the checks of every selected op that ask who the reviewer is
// and what is stored. It runs no hook, so that none runs for a selection that
// is refused. Refusals are collected; an error ends the apply.
func (a *applyRun) judge(ctx context.Context) error {
	for _, c := range a.creates {
		a.judgeCreate(a.as(ctx, c.editedBy), c)
	}
	var changed []*applyUpdate
	for _, u := range a.updates {
		write, err := a.judgeChange(a.as(ctx, u.editedBy), u)
		switch {
		case err != nil:
			return err
		case write:
			changed = append(changed, u)
		default:
			a.done(OutcomeAlready, nil, u.seqs...)
		}
	}
	a.updates = changed
	if err := a.judgeRelations(ctx); err != nil {
		return err
	}
	return a.judgeDeletes(ctx)
}

func (a *applyRun) judgeCreate(ctx context.Context, c *applyCreate) {
	op := c.create
	opts := entity.CreateOptions{Prefix: op.Prefix, Variant: op.Variant, Face: c.ref.Face}
	if !op.Generated {
		opts.ID = c.ref.ID
	}
	carrier := &entity.Entity{Type: c.typ, Properties: maps.Clone(c.patch.Properties)}
	if c.patch.Content != nil {
		carrier.Content = *c.patch.Content
	}
	err := prepareCreate(ctx, a.m, carrier, opts, carrier.Properties)
	if err == nil {
		c.args = createCoreArgs(a.m, carrier, opts)
		if op.Generated {
			c.args.allocated = c.ref.ID
		}
		c.candidate, _, err = buildCandidateEntity(ctx, a.m.deps.advisory(), c.typ, c.args)
	}
	if err == nil {
		err = requireFreeRow(ctx, a.m.deps.Store, c.candidate)
	}
	if err == nil {
		err = a.chainCreate(ctx, c, opts)
	}
	if err != nil {
		a.refuseRow(c.foldedRow, err)
	}
}

// chainCreate refuses a patch that builds on a value the create does not
// give: the reviewer took it out of the create, or the template changed.
func (a *applyRun) chainCreate(ctx context.Context, c *applyCreate, opts entity.CreateOptions) error {
	if len(c.chain) == 0 && len(c.bodies) == 0 {
		return nil
	}
	carrier := &entity.Entity{Type: c.typ, Properties: maps.Clone(c.create.Values)}
	if c.create.Content != nil {
		carrier.Content = *c.create.Content
	}
	args := createCoreArgs(a.m, carrier, opts)
	args.allocated = c.args.allocated
	base, _, err := buildCandidateEntity(ctx, a.m.deps.advisory(), c.typ, args)
	if err != nil {
		return err
	}
	for name, chain := range c.chain {
		if !entity.SameValue(chain[0], base.Properties[name]) {
			a.refuse(c.by[name][0], &ChangeConflictError{Property: name, Reason: reasonChainBroken})
		}
	}
	if len(c.bodies) > 0 && c.bodies[0] != base.Content {
		a.refuse(c.by[bodyKey][0], &ChangeConflictError{Reason: "the text " + reasonChainBroken})
	}
	return nil
}

// requireFreeRow refuses a row that is stored, and an id that another entity
// holds: in other case, or with another type. The store refuses the same on a
// create.
func requireFreeRow(ctx context.Context, st store.Store, e *entity.Entity) error {
	headers, err := store.FamilyHeaders(ctx, st, e.ID)
	if err != nil {
		return err
	}
	taken := slices.ContainsFunc(headers, func(h store.EntityHeader) bool {
		return h.Face == e.Face || h.Type != e.Type
	})
	if len(headers) == 0 {
		if taken, err = st.IDTakenFolded(ctx, e.ID, ""); err != nil {
			return err
		}
	}
	if taken {
		return fmt.Errorf("%w: %s", ErrEntityAlreadyExists, entity.FormatStateRef(e.ID, e.Face))
	}
	return nil
}

// judgeChange runs the gates on every value the patches name, and compares
// the stored values with their bases only after that, masked by what the
// reviewer may read. It reports whether there is something to write.
func (a *applyRun) judgeChange(ctx context.Context, u *applyUpdate) (bool, error) {
	stored, updated, gated, err := mergeRow(ctx, a, u)
	if err == nil && stored.Type != u.typ {
		err = &ChangeConflictError{Reason: "the entity has another type now"}
	}
	if err != nil {
		a.refuseRow(u.foldedRow, err)
		a.report.note(u, nil, nil, nil)
		return true, nil
	}
	hidden := hiddenFields(ctx, a.m, stored)
	masked := make(map[string]string, len(gated)+len(hidden))
	for name := range gated {
		masked[name] = reasonUnwritable
	}
	for name := range hidden {
		masked[name] = reasonUnreadable
	}
	states, err := judgeValues(u.foldedRow, stored, masked, a.diffs)
	if err != nil {
		return false, err
	}
	a.report.note(u, stored, hidden, states)
	if !a.keepChanges(u.foldedRow, stored, updated, states) {
		if u.resolvedBy != "" {
			a.resolved[u.ref] = store.VersionOf(stored)
		}
		return false, nil
	}
	u.stored, u.updated = stored, updated
	if err = checkRowRefs(ctx, a.m, updated, stored, nil); err != nil {
		a.refuseRow(u.foldedRow, err)
	}
	deps := a.m.deps
	err = deps.Transitions.EnforceUpdate(ctx, stored, updated, deps.TransitionChecks.Guard, deps.TransitionChecks.Graph)
	if errors.Is(err, transitions.ErrGuardDenied) {
		refused := u.blame(err)
		err = a.m.mapTransitionError(ctx, acl.NewEntitySubject(updated.Type, updated.ID, updated.Face), err)
		for _, seq := range refused {
			a.refuse(seq, err)
		}
	}
	return true, nil
}

// mergeRow is [mergePatch] for the patch of u in the run a. A Check takes a property the
// field gate refuses out of the patch and asks again, so that the refusal is a
// conflict of that property only; gated returns those properties.
func mergeRow(
	ctx context.Context, a *applyRun, u *applyUpdate,
) (stored, updated *entity.Entity, gated map[string]bool, err error) {
	gated = map[string]bool{}
	patch := u.patch
	addr := entity.FormatStateRef(u.ref.ID, u.ref.Face)
	for {
		stored, updated, _, err = mergePatch(ctx, a.m, addr, patch, "", patchPre{})
		name := gatedProperty(err, patch)
		if a.report == nil || name == "" || gated[name] {
			return stored, updated, gated, err
		}
		gated[name] = true
		patch = withoutKey(patch, name)
	}
}

// gatedProperty returns the key of [foldedRow.by] that the field gate's
// refusal err names, when patch holds it.
func gatedProperty(err error, patch entity.Patch) string {
	if err == nil || !isFieldRefusal(err) {
		return ""
	}
	for _, name := range refusedProperties(err) {
		if _, sets := patch.Properties[name]; sets || slices.Contains(patch.MetaUnset, name) {
			return name
		}
		if name == bodyKey && patch.Content != nil {
			return name
		}
	}
	return ""
}

// isFieldRefusal reports whether err is a refusal of the field gate, not of
// the row.
func isFieldRefusal(err error) bool {
	var denied interface{ DeniedProperty() string }
	return errors.As(err, &denied)
}

// withoutKey returns p without the key of [foldedRow.by] name.
func withoutKey(p entity.Patch, name string) entity.Patch {
	if name == bodyKey {
		p.Content = nil
		return p
	}
	p.Properties = maps.Clone(p.Properties)
	delete(p.Properties, name)
	p.MetaUnset = slices.DeleteFunc(slices.Clone(p.MetaUnset), func(n string) bool { return n == name })
	return p
}

// judgeRelations authorizes the relates and unrelates and collects what is
// left to write. A relation that exists, or is gone, already has its outcome.
func (a *applyRun) judgeRelations(ctx context.Context) error {
	a.relations = applyRelations{
		seqOf: map[entity.RelationKey]int{}, editedBy: map[entity.RelationKey]string{},
		ends: map[string]string{}, sources: map[entity.Ref]store.EntityVersion{}, commits: &commitList{},
		rp: relationReplace{m: a.m, leaving: map[entity.RelationKey]bool{}},
	}
	r := &a.relations
	r.rp.attribute = func(ctx context.Context, key entity.RelationKey) context.Context {
		return a.as(ctx, r.editedBy[key])
	}
	plan := a.relationPlan()
	for _, op := range a.req.Ops {
		if op.State != ChangeSelected || !op.onEdge() {
			continue
		}
		judge := a.judgeUnrelate
		if op.Kind == ChangeRelate {
			judge = a.judgeRelate
		}
		write, err := judge(a.as(ctx, op.EditedBy), plan, op)
		switch {
		case err != nil:
			a.refuse(op.Seq, err)
		case !write:
			a.done(OutcomeAlready, nil, op.Seq)
		default:
			r.seqOf[op.Relation], r.editedBy[op.Relation] = op.Seq, op.EditedBy
		}
	}
	if r.empty() || len(a.refused) > 0 || a.report != nil {
		return nil
	}
	return a.judgeClears(a.as(ctx, ""))
}

// judgeClears authorizes deleting the relations that the selection puts out
// of scope (`on_change: clear`).
func (a *applyRun) judgeClears(ctx context.Context) error {
	rp := &a.relations.rp
	clears, err := checkScopes(ctx, a.m.deps.scopes, a.m.deps.Store, rp.createKeys(), rp.removes)
	if err != nil {
		return err
	}
	if err := authorizeClears(ctx, a.m, a.m.deps.Store, clears); err != nil {
		return err
	}
	if err := a.requireAgreed(ctx, clears); err != nil {
		return err
	}
	return rp.scope.prepass(ctx, a.m, rp.createKeys(), rp.removes)
}

// requireAgreed fails with a [*ClearsError] when clears holds a relation the
// reviewer can see and did not agree to.
func (a *applyRun) requireAgreed(ctx context.Context, clears []*entity.Relation) error {
	seen, err := previewTakes(ctx, a.m, deleteTakes{relations: clears})
	if err != nil {
		return err
	}
	for _, key := range seen.Relations {
		if !slices.Contains(a.req.Clears, key) {
			return &ClearsError{Relations: seen.Relations}
		}
	}
	return nil
}

// relationPlan returns the planner's lookups for relations, which know the
// entities that the selection creates.
func (a *applyRun) relationPlan() *opPlan {
	ops := make([]ChangeOp, 0, len(a.creates))
	for _, c := range a.creates {
		ops = append(ops, c.create.ChangeOp)
	}
	return &opPlan{m: a.m, sib: newSiblings(ops)}
}

// judgeRelate runs the checks of a relation create and reports whether the
// relation has to be written.
func (a *applyRun) judgeRelate(ctx context.Context, p *opPlan, op ApplyOp) (bool, error) {
	key := op.Relation
	if err := validTail(key.FromFace); err != nil {
		return false, err
	}
	source, created, srcErr := p.relationSource(ctx, key)
	target, _, err := p.plannedTarget(ctx, key.To)
	if err != nil {
		return false, err
	}
	opts := entity.RelationOptions{Properties: op.Values, Content: op.Content}
	rel, err := prepareRelationFrom(ctx, a.m, key, opts, source, srcErr, target)
	if err != nil {
		return false, err
	}
	sources, err := a.edgeSources(ctx, p, key)
	if err != nil {
		return false, err
	}
	if err := judgeRelationOp(ctx, a.m, sources, key.Type, acl.OpCreate); err != nil {
		return false, err
	}
	if err := a.checkMeta(ctx, sources, key.Type, op.Values); err != nil {
		return false, err
	}
	if _, gErr := a.m.deps.Store.GetRelation(ctx, key); gErr == nil {
		return false, nil
	} else if !errors.Is(gErr, store.ErrNotFound) {
		return false, gErr
	}
	r := &a.relations
	if len(created) == 0 {
		r.ends[key.From] = source.typ
	}
	if target == nil {
		stored, fErr := lookupFamily(ctx, a.m.deps.Store, key.To)
		if fErr != nil {
			return false, fErr
		}
		r.ends[key.To] = stored.typ
	}
	r.rp.creates = append(r.rp.creates, RelationCreate{Key: key, Opts: opts})
	r.rp.rels = append(r.rp.rels, rel)
	return true, nil
}

// checkMeta asks the field gate about the relation's own properties, on each
// source the relation rules judge.
func (a *applyRun) checkMeta(ctx context.Context, sources []acl.EdgeSource, relType string, set map[string]any) error {
	if len(set) == 0 {
		return nil
	}
	for _, src := range sources {
		if err := a.m.deps.FieldGate.CheckRelationMetaWrite(ctx, src, relType, set, nil); err != nil {
			return recordFieldDenial(ctx, a.m, src.Row, err)
		}
	}
	return nil
}

// edgeSources is [relationSources] for an edge of the selection. The rows
// that the selection creates and updates are judged as it writes them, in
// place of the stored rows. The relation rules are asked again at the apply:
// an edge may be allowed only because a patch in the selection changes its
// source, and the state may have changed since the plan. Without a field
// gate nothing is judged.
func (a *applyRun) edgeSources(ctx context.Context, p *opPlan, key entity.RelationKey) ([]acl.EdgeSource, error) {
	if !fieldGated(a.m) {
		return nil, nil
	}
	rows := a.candidates(sourceCreates(p.sib, key))
	var sources []acl.EdgeSource
	var err error
	switch {
	case len(rows) == 0:
		sources, err = relationSources(ctx, a.m, key, nil)
	case !key.FromFace.IsImplicit() || len(metamodel.FaceOrderOf(a.m.deps.Meta, rows[0].Type)) == 0:
		sources = []acl.EdgeSource{{Row: rows[0]}}
	default:
		var stored []*entity.Entity
		if _, stored, err = sourceRows(ctx, a.m, key.From); err != nil {
			return nil, err
		}
		stored = slices.DeleteFunc(stored, func(e *entity.Entity) bool {
			return slices.ContainsFunc(rows, func(c *entity.Entity) bool { return c.Face == e.Face })
		})
		sources, err = sourcesOfRows(ctx, a.m, slices.Concat(rows, stored))
	}
	if err != nil {
		return nil, err
	}
	for i := range sources {
		written := asWritten(a.updates, sources[i].Row)
		if written == sources[i].Row && !a.isCandidate(written) {
			a.relations.sources[written.Ref()] = store.VersionOf(written)
		}
		sources[i].Row = written
	}
	return sources, nil
}

// asWritten returns the row that updates write in place of row, or row.
func asWritten(updates []*applyUpdate, row *entity.Entity) *entity.Entity {
	for _, u := range updates {
		if u.ref == row.Ref() && u.updated != nil {
			return u.updated
		}
	}
	return row
}

// isCandidate reports whether row is the row of a create in the selection.
func (a *applyRun) isCandidate(row *entity.Entity) bool {
	return slices.ContainsFunc(a.creates, func(c *applyCreate) bool { return c.candidate == row })
}

// candidates returns the rows that the creates in ops will write.
func (a *applyRun) candidates(ops []ChangeOp) []*entity.Entity {
	var out []*entity.Entity
	for _, op := range ops {
		for _, c := range a.creates {
			if c.ref == op.Ref && c.candidate != nil {
				out = append(out, c.candidate)
			}
		}
	}
	return out
}

// judgeUnrelate runs the checks of a relation delete and reports whether the
// relation is still there. An end that is missing or hidden is reported as
// [Manager.DeleteRelation] reports it.
func (a *applyRun) judgeUnrelate(ctx context.Context, p *opPlan, op ApplyOp) (bool, error) {
	key := op.Relation
	if err := validTail(key.FromFace); err != nil {
		return false, err
	}
	source, err := lookupSource(ctx, a.m, key.From, key.FromFace)
	req := RelationDeleteRequest(a.m.deps.Meta, key.Type, source.typ, key.From, key.FromFace)
	if aErr := a.m.authorizeAndAudit(ctx, req); aErr != nil {
		return false, aErr
	}
	if err == nil {
		_, err = requireVisibleTarget(ctx, a.m, key.To)
	}
	if err != nil {
		return false, fmt.Errorf("delete relation: %w", err)
	}
	sources, err := a.edgeSources(ctx, p, key)
	if err != nil {
		return false, err
	}
	if err := judgeRelationOp(ctx, a.m, sources, key.Type, acl.OpDelete); err != nil {
		return false, err
	}
	if _, gErr := a.m.deps.Store.GetRelation(ctx, key); errors.Is(gErr, store.ErrNotFound) {
		return false, nil
	} else if gErr != nil {
		return false, gErr
	}
	a.relations.rp.removes = append(a.relations.rp.removes, key)
	a.relations.rp.leaving[key] = true
	return true, nil
}
