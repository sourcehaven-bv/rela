package entitymanager

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/Sourcehaven-BV/rela/internal/acl"
	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/metamodel"
	"github.com/Sourcehaven-BV/rela/internal/store"
)

// Every proposed delete gets this warning. It says nothing about the entity at
// hand, because the proposer may not be able to see all its relations.
const (
	warningDeletesRelations = "delete_takes_relations"
	deletesRelations        = "a delete also removes the relations of what it deletes, and what that owns, " +
		"including items that you cannot see"
)

// opPlan plans one op. m is a planning handle, so nothing it calls can write.
type opPlan struct {
	m   *Manager
	sib siblings
	// self is the planned create that the checks run for again, when a later
	// op builds on it. Zero for a new create.
	self entity.Ref
}

// Plan checks op as a write by the principal on ctx and returns it ready to
// store. earlier are the open ops of the same changeset in order, as Plan
// returned them, without those on a stored row that the principal cannot read any
// more, see [Changesets.Readable]. A refusal has the error type of the ordinary
// write, or is a [PlanRefusedError] for a conflict with an earlier op.
//
// Plan writes nothing and runs no hook or automation. It records no audit row
// either: the caller records a refusal as a denied write and limits how often
// a proposer may ask, as a refusal tells them what an ordinary write would.
//
// See the entitymanager AGENTS.md, "Planning a changeset op", for the checks
// that only the apply makes.
func (c *Changesets) Plan(ctx context.Context, earlier []ChangeOp, op ChangeOp) (PlannedOp, error) {
	sib := newSiblings(earlier)
	m := planningHandle(c.m)
	m.deps.ReservedIDs = withSiblings{ReservedIDs: c.m.deps.ReservedIDs, sib: sib}
	p := &opPlan{m: m, sib: sib}
	if err := op.checkShape(); err != nil {
		return PlannedOp{}, err
	}
	op.Origin, op.ToOrigin = 0, 0
	switch op.Kind {
	case ChangeCreate:
		return p.create(ctx, op)
	case ChangePatch:
		return p.patch(ctx, op)
	case ChangeDelete:
		return p.remove(ctx, op)
	case ChangeRelate:
		return p.relate(ctx, op)
	case ChangeUnrelate:
		return p.unrelate(ctx, op)
	}
	return PlannedOp{}, fmt.Errorf("entitymanager: Plan: unknown kind %q", op.Kind)
}

// Readable returns those of refs that are stored and that the principal on ctx
// can read. A ref without a face is the entity: one readable face is enough. It
// reads all of them in one query.
func (c *Changesets) Readable(ctx context.Context, refs []entity.Ref) (map[entity.Ref]bool, error) {
	return readableRefs(ctx, c.m, refs)
}

func readableRefs(ctx context.Context, m *Manager, refs []entity.Ref) (map[entity.Ref]bool, error) {
	ids := make([]string, 0, len(refs))
	for _, ref := range refs {
		ids = append(ids, ref.ID)
	}
	slices.Sort(ids)
	families, err := lookupFamilies(ctx, m.deps.Store, slices.Compact(ids))
	if err != nil {
		return nil, err
	}
	gate, set := faceGateOf(m), readableFaceSet(nil)
	if gate != nil && len(families) > 0 {
		found := slices.Collect(maps.Values(families))
		byType := idsByType(found, func(f entityFamily) (string, string) { return f.typ, f.id })
		if set, err = askFaceGate(ctx, gate, byType); err != nil {
			return nil, err
		}
	}
	out := make(map[entity.Ref]bool, len(refs))
	for _, ref := range refs {
		fam := families[ref.ID]
		if slices.ContainsFunc(fam.faces, func(face entity.Face) bool {
			return (ref.Face.IsImplicit() || face == ref.Face) && (gate == nil || set.readable(fam.typ, fam.id, face))
		}) {

			out[ref] = true
		}
	}
	return out, nil
}

func (p *opPlan) create(ctx context.Context, op ChangeOp) (PlannedOp, error) {
	op.Generated = op.Ref.ID == ""
	e, warnings, err := p.candidate(ctx, op, "")
	if err != nil {
		return PlannedOp{}, err
	}
	op.Ref = e.Ref()
	if op.AddsFace, err = p.addsFace(ctx, e); err != nil {
		return PlannedOp{}, err
	}
	op.Values = pickValues(e.Properties, slices.Collect(maps.Keys(op.Values))...)
	return PlannedOp{Op: op, Warnings: warnings}, nil
}

// addsFace reports whether the entity of the new row e is stored and readable.
func (p *opPlan) addsFace(ctx context.Context, e *entity.Entity) (bool, error) {
	if e.Face.IsImplicit() {
		return false, nil
	}
	family := entity.Ref{ID: e.ID, Face: entity.ImplicitFace}
	readable, err := readableRefs(ctx, p.m, []entity.Ref{family})
	return readable[family], err
}

// candidate runs the checks of a create of op and returns the entity it would
// write. allocated is the id an earlier plan gave the op; the caller did not
// choose it, so the rule against custom ids does not apply.
func (p *opPlan) candidate(
	ctx context.Context, op ChangeOp, allocated string,
) (*entity.Entity, []entity.Warning, error) {
	opts := entity.CreateOptions{ID: op.Ref.ID, Prefix: op.Prefix, Variant: op.Variant, Face: op.Ref.Face}
	if allocated != "" {
		opts.ID = ""
	}
	carrier := &entity.Entity{Type: op.Type, Properties: maps.Clone(op.Values)}
	if op.Content != nil {
		carrier.Content = *op.Content
	}
	if err := prepareCreate(ctx, p.m, carrier, opts, carrier.Properties); err != nil {
		return nil, nil, err
	}
	args := createCoreArgs(p.m, carrier, opts)
	args.allocated = allocated
	e, warnings, err := buildCandidateEntity(ctx, p.m.deps.advisory(), op.Type, args)
	if err != nil {
		return nil, nil, err
	}
	if err := p.m.deps.Transitions.EnforceCreate(ctx, e); err != nil {
		return nil, nil, err
	}
	if err := p.requireFree(ctx, e); err != nil {
		return nil, nil, err
	}
	if err := checkUniqueProperties(ctx, p.m.deps.Meta, p.m.deps.Store, e, ""); err != nil {
		return nil, nil, err
	}
	return e, warnings, p.checkPlannedUnique(e)
}

// checkPlannedUnique refuses a unique value that an earlier op gives another
// entity: the two could never both be accepted.
func (p *opPlan) checkPlannedUnique(e *entity.Entity) error {
	wants := uniqueValues(p.m.deps.Meta, e)
	if len(wants) == 0 {
		return nil
	}
	for _, other := range p.sib.rows() {
		if other.ID == e.ID || other.Type != e.Type || other.Face != e.Face {
			continue
		}
		for _, have := range uniqueValues(p.m.deps.Meta, other) {
			if slices.Contains(wants, have) {
				return refusePlan("an earlier change in this proposal already uses this value of %s", have.name)
			}
		}
	}
	return nil
}

// requireFree is [requireFreeRow] that also refuses a row that an earlier op
// creates.
func (p *opPlan) requireFree(ctx context.Context, e *entity.Entity) error {
	if p.plannedElsewhere(e) {
		return fmt.Errorf("%w: %s", ErrEntityAlreadyExists, entity.FormatStateRef(e.ID, e.Face))
	}
	return requireFreeRow(ctx, p.m.deps.Store, e)
}

// plannedElsewhere reports whether an earlier create clashes with e. The
// create that e itself stands for, when a patch builds on it, does not.
func (p *opPlan) plannedElsewhere(e *entity.Entity) bool {
	return slices.ContainsFunc(p.sib.creates, func(op ChangeOp) bool {
		if op.Ref == p.self || !strings.EqualFold(op.Ref.ID, e.ID) {
			return false
		}
		return op.Ref.ID != e.ID || op.Type != e.Type || op.Ref.Face == e.Face
	})
}

func (p *opPlan) patch(ctx context.Context, op ChangeOp) (PlannedOp, error) {
	if created := p.sib.created(op.Ref.ID, op.Ref.Face); len(created) > 0 && created[len(created)-1].Ref == op.Ref {
		return p.patchCreated(ctx, created[len(created)-1], op)
	}
	if p.sib.gone(op.Ref.ID, op.Ref.Face) {
		return PlannedOp{}, errDeletedEarlier(op.Ref.ID)
	}
	id := entity.FormatStateRef(op.Ref.ID, op.Ref.Face)
	earlier := p.sib.patchesOf(op.Ref, 0)
	var before *entity.Entity
	if len(earlier) > 0 {
		_, planned, _, err := mergePatch(ctx, p.m, id, foldPatches(earlier...), "", patchPre{})
		if err != nil {
			return PlannedOp{}, err
		}
		before = planned
		if op, err = p.resolveRows(ctx, before, op); err != nil {
			return PlannedOp{}, err
		}
	}
	full := foldPatches(slices.Concat(earlier, []ChangeOp{op})...)
	full.Rows = op.Rows
	stored, updated, _, err := mergePatch(ctx, p.m, id, full, "", patchPre{})
	if err != nil {
		return PlannedOp{}, err
	}
	if before == nil {
		before = stored
	}
	warnings, err := p.judgeUpdate(ctx, stored, updated, op.touched())
	if err != nil {
		return PlannedOp{}, err
	}
	op.Ref, op.Type = stored.Ref(), stored.Type
	return plannedPatch(op, before, updated, warnings), nil
}

// patchCreated plans a patch of an entity that the earlier op created
// creates. Both are accepted as one create, so the result is judged as one.
func (p *opPlan) patchCreated(ctx context.Context, created, op ChangeOp) (PlannedOp, error) {
	op.Type, op.Origin = created.Type, created.Seq
	earlier := slices.Concat([]ChangeOp{created}, p.sib.patchesOf(created.Ref, created.Seq))
	before, _, err := p.again(ctx, created, earlier)
	if err != nil {
		return PlannedOp{}, err
	}
	if op, err = p.resolveRows(ctx, before, op); err != nil {
		return PlannedOp{}, err
	}
	after, warnings, err := p.again(ctx, created, append(earlier, op))
	if err != nil {
		return PlannedOp{}, err
	}
	for _, name := range op.Unset {
		if _, still := after.Properties[name]; still {
			return PlannedOp{}, refusePlan("a new %s always gets %s; set another value instead", created.Type, name)
		}
	}
	planned := plannedPatch(op, before, after, warnings)
	planned.Needs = []int{created.Seq}
	return planned, nil
}

// again runs the checks of an earlier create once more, with ops, the create
// itself and patches of its entity, folded into it.
func (p *opPlan) again(
	ctx context.Context, created ChangeOp, ops []ChangeOp,
) (*entity.Entity, []entity.Warning, error) {
	folded := foldPatches(ops...)
	created.Values, created.Content = folded.Properties, folded.Content
	rerun := *p
	rerun.self = created.Ref
	return rerun.candidate(ctx, created, created.Ref.ID)
}

// resolveRows turns the row ops of op into the value they give on before.
func (p *opPlan) resolveRows(ctx context.Context, before *entity.Entity, op ChangeOp) (ChangeOp, error) {
	if len(op.Rows) == 0 {
		return op, nil
	}
	patch := entity.Patch{Properties: maps.Clone(op.Values), Rows: op.Rows, MetaUnset: op.Unset}
	resolved, err := gatedRowOps(ctx, p.m, before, patch, false)
	if err != nil {
		return op, err
	}
	op.Values, op.Rows = resolved.Properties, nil
	return op, nil
}

// plannedPatch is the op to store for a patch that takes before to after.
func plannedPatch(op ChangeOp, before, after *entity.Entity, warnings []entity.Warning) PlannedOp {
	out := PlannedOp{Base: pickValues(before.Properties, op.touched()...), Warnings: warnings}
	if op.Content != nil {
		out.BaseContent = &before.Content
	}
	set := slices.Concat(slices.Collect(maps.Keys(op.Values)), slices.Collect(maps.Keys(op.Rows)))
	op.Values, op.Rows = pickValues(after.Properties, set...), nil
	out.Op = op
	return out
}

// judgeUpdate runs the checks of an update that takes stored to updated,
// without hooks, automations and what only the apply checks. It returns the soft
// findings on the properties in names. Findings on other properties are left
// out: the proposer may not be able to see those.
func (p *opPlan) judgeUpdate(
	ctx context.Context, stored, updated *entity.Entity, names []string,
) ([]entity.Warning, error) {
	deps := p.m.deps
	normalizeStoredProps(deps.Meta, updated.Type, updated.Properties, stored)
	if err := deps.Computed.Evaluate(ctx, updated); err != nil {
		return nil, err
	}
	found := rowsShapeAsWarning(
		metamodel.NewValidator(deps.Meta).ValidateEntity(updated.ID, updated.Type, updated.Properties),
		stored, updated.Properties)
	if hard := structuralErrors(found); len(hard) > 0 {
		return nil, newValidationError(hard)
	}
	if err := deps.Transitions.EnforceUpdate(
		ctx, stored, updated, deps.TransitionGuard, deps.TransitionGraph,
	); err != nil {
		return nil, p.m.mapTransitionError(ctx, acl.NewEntitySubject(updated.Type, updated.ID, updated.Face), err)
	}
	if err := checkRowRefs(ctx, p.m, updated, stored); err != nil {
		return nil, err
	}
	if err := checkUniqueProperties(ctx, deps.Meta, deps.Store, updated, updated.ID); err != nil {
		return nil, err
	}
	if err := p.checkPlannedUnique(updated); err != nil {
		return nil, err
	}
	named := slices.DeleteFunc(found, func(e *metamodel.ValidationError) bool {
		return !slices.Contains(names, e.Property)
	})
	_, warnings := partitionValidationErrors(ValidationAdvisory, named)
	return warnings, nil
}

// remove plans a delete: of the whole entity for an implicit face, and of one
// face otherwise. Accepting it takes the relations along, so the proposer
// needs the right to delete those too.
func (p *opPlan) remove(ctx context.Context, op ChangeOp) (PlannedOp, error) {
	id := op.Ref.ID
	if p.sib.mentions(id) {
		return PlannedOp{}, refusePlan(
			"an earlier change in this proposal already touches %s; propose the delete in another one", id)
	}
	takes, err := judgeDelete(ctx, p.m, op.Ref)
	if err != nil {
		return PlannedOp{}, err
	}
	typ := takes.rows[0].Type
	if op.Ref.Face.IsImplicit() && len(p.m.deps.Meta.Entities[typ].Faces) > 0 {
		return PlannedOp{}, refusePlan("%s has faces; propose to delete each face by itself", id)
	}
	return PlannedOp{
		Op: ChangeOp{Kind: ChangeDelete, Type: typ, Ref: op.Ref}, BaseVersion: rowsVersion(takes.rows),
		TakesRelations: takes.whole && len(takes.relations) > 0,
		Warnings:       []entity.Warning{{Code: warningDeletesRelations, Detail: deletesRelations}},
	}, nil
}

// rowsVersion identifies the stored state of rows, whatever their order.
func rowsVersion(rows []*entity.Entity) string {
	parts := make([]string, 0, len(rows))
	for _, e := range rows {
		parts = append(parts, string(e.Face)+"\x00"+string(store.VersionOf(e)))
	}
	slices.Sort(parts)
	sum := sha256.Sum256([]byte(strings.Join(parts, "\x00")))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

func (p *opPlan) relate(ctx context.Context, op ChangeOp) (PlannedOp, error) {
	key := op.Relation
	if err := p.requireOpenEdge(ctx, key); err != nil {
		return PlannedOp{}, err
	}
	source, created, srcErr := p.relationSource(ctx, key)
	target, head, err := p.plannedTarget(ctx, key.To)
	if err != nil {
		return PlannedOp{}, err
	}
	opts := entity.RelationOptions{Properties: op.Values, Content: op.Content}
	if _, err = prepareRelationFrom(ctx, p.m, key, opts, source, srcErr, target); err != nil {
		return PlannedOp{}, err
	}
	sources, err := p.edgeSources(ctx, key)
	if err != nil {
		return PlannedOp{}, err
	}
	err = p.checkMeta(ctx, sources, key.Type, op.Values)
	if err != nil {
		return PlannedOp{}, err
	}
	if _, err = p.m.deps.Store.GetRelation(ctx, key); err == nil {
		return PlannedOp{}, fmt.Errorf("%w: %s --%s--> %s", ErrRelationAlreadyExists,
			entity.FormatStateRef(key.From, key.FromFace), key.Type, key.To)
	} else if !errors.Is(err, store.ErrNotFound) {
		return PlannedOp{}, err
	}
	if err := judgeRelationOp(ctx, p.m, sources, key.Type, acl.OpCreate); err != nil {
		return PlannedOp{}, err
	}
	var needs []int
	for _, need := range slices.Concat(created, head) {
		needs = append(needs, need.Seq)
	}
	slices.Sort(needs)
	if len(created) > 0 {
		op.Origin = created[0].Seq
	}
	if len(head) > 0 {
		op.ToOrigin = head[0].Seq
	}
	return PlannedOp{Op: op, Needs: slices.Compact(needs)}, nil
}

func (p *opPlan) unrelate(ctx context.Context, op ChangeOp) (PlannedOp, error) {
	key := op.Relation
	if err := validTail(key.FromFace); err != nil {
		return PlannedOp{}, err
	}
	if err := p.requireOpenEdge(ctx, key); err != nil {
		return PlannedOp{}, err
	}
	source, err := lookupSource(ctx, p.m, key.From, key.FromFace)
	if aclErr := p.m.authorizeAndAudit(ctx,
		RelationDeleteRequest(p.m.deps.Meta, key.Type, source.typ, key.From, key.FromFace)); aclErr != nil {
		return PlannedOp{}, aclErr
	}
	if err == nil {
		_, err = requireVisibleTarget(ctx, p.m, key.To)
	}
	if err == nil {
		_, err = p.m.deps.Store.GetRelation(ctx, key)
	}
	if err != nil {
		return PlannedOp{}, fmt.Errorf("delete relation: %w", err)
	}
	sources, err := p.edgeSources(ctx, key)
	if err != nil {
		return PlannedOp{}, err
	}
	if err := judgeRelationOp(ctx, p.m, sources, key.Type, acl.OpDelete); err != nil {
		return PlannedOp{}, err
	}
	return PlannedOp{Op: ChangeOp{Kind: ChangeUnrelate, Relation: key}}, nil
}

// lastFaceGone reports whether the earlier ops delete every face of id that
// the caller can read, and create none.
func (p *opPlan) lastFaceGone(ctx context.Context, id string) (bool, error) {
	if !slices.ContainsFunc(p.sib.deletes, func(d entity.Ref) bool { return d.ID == id }) ||
		len(p.sib.created(id, entity.ImplicitFace)) > 0 {

		return false, nil
	}
	readable, err := readableSiblingFaces(ctx, faceGateOf(p.m), p.m.deps.Store, id, entity.ImplicitFace)
	if err != nil {
		return false, err
	}
	for face, ok := range readable {
		if ok && !p.sib.gone(id, face) {
			return false, nil
		}
	}
	return true, nil
}

// requireOpenEdge refuses a relation that an earlier op adds or removes, and
// one whose ends an earlier op deletes.
func (p *opPlan) requireOpenEdge(ctx context.Context, key entity.RelationKey) error {
	for _, id := range []string{key.From, key.To} {
		last, err := p.lastFaceGone(ctx, id)
		if err != nil {
			return err
		}
		if last {
			return errDeletedEarlier(id)
		}
	}
	switch {
	case p.sib.edges[key]:
		return refusePlan(
			"an earlier change in this proposal already adds or removes this relation; propose this in another one")
	case p.sib.gone(key.From, key.FromFace):
		return errDeletedEarlier(key.From)
	case p.sib.gone(key.To, entity.ImplicitFace):
		return errDeletedEarlier(key.To)
	}
	return nil
}

func errDeletedEarlier(id string) error {
	return refusePlan("an earlier change in this proposal deletes %s, so it cannot use or change that", id)
}

// relationSource looks up the source of a relation: the face that
// an earlier op creates when key names it, else a stored entity the caller can
// see, else the one the earlier creates in created make.
func (p *opPlan) relationSource(
	ctx context.Context, key entity.RelationKey,
) (source entityFamily, created []ChangeOp, err error) {
	created = p.sib.created(key.From, key.FromFace)
	if len(created) > 0 && !key.FromFace.IsImplicit() {
		created = created[len(created)-1:]
		source = createdFamily(created)
		headers, headErr := store.FamilyHeaders(ctx, p.m.deps.Store, key.From)
		source.planned = len(headers) == 0
		return source, created, headErr
	}
	source, err = lookupSource(ctx, p.m, key.From, key.FromFace)
	if len(created) > 0 && errors.Is(err, store.ErrNotFound) {
		source = createdFamily(created)
		source.planned = true
		return source, created, nil
	}
	return source, nil, err
}

// plannedTarget returns the target of a relation when only earlier creates
// make it. The family is nil for any other target, which
// [prepareRelationFrom] then looks up itself.
func (p *opPlan) plannedTarget(ctx context.Context, to string) (*entityFamily, []ChangeOp, error) {
	created := p.sib.created(to, entity.ImplicitFace)
	if len(created) == 0 {
		return nil, nil, nil
	}
	_, err := requireVisibleTarget(ctx, p.m, to)
	if !errors.Is(err, store.ErrNotFound) {
		return nil, nil, err
	}
	family := createdFamily(created)
	return &family, created[:1], nil
}

// createdFamily is the family that creates, which is not empty, will write.
func createdFamily(creates []ChangeOp) entityFamily {
	out := entityFamily{id: creates[0].Ref.ID, typ: creates[0].Type}
	for _, op := range creates {
		out.faces = append(out.faces, op.Ref.Face)
	}
	return out
}

// edgeSources is [relationSources] as it would answer after the earlier ops,
// with the rows they create and the values they give. A created row counts as
// a hidden face unless the caller reads every row like it: no stored row can
// answer whether they will read this one.
func (p *opPlan) edgeSources(ctx context.Context, key entity.RelationKey) ([]acl.EdgeSource, error) {
	if !fieldGated(p.m) {
		return nil, nil
	}
	rows, err := p.createdRows(ctx, key)
	if err != nil {
		return nil, err
	}
	var sources []acl.EdgeSource
	switch {
	case len(rows) == 0:
		sources, err = relationSources(ctx, p.m, key, nil)
	case !key.FromFace.IsImplicit():
		sources = []acl.EdgeSource{{Row: rows[0]}}
	default:
		var stored []*entity.Entity
		if _, stored, err = sourceRows(ctx, p.m, key.From); err != nil {
			return nil, err
		}
		sources, err = sourcesOfRows(ctx, p.m, slices.Concat(rows, stored))
	}
	if err != nil {
		return nil, err
	}
	for i := range rows {
		all, readErr := readsEveryRow(ctx, p.m, rows[i].Type, rows[i].Face)
		if readErr != nil {
			return nil, readErr
		}
		sources[i].HiddenFace = !all
	}
	for i := len(rows); i < len(sources); i++ {
		if sources[i].Row, err = p.patched(ctx, sources[i].Row); err != nil {
			return nil, err
		}
	}
	return sources, nil
}

// createdRows returns the rows that the earlier ops create for the source of
// key, with the patches of those rows.
func (p *opPlan) createdRows(ctx context.Context, key entity.RelationKey) ([]*entity.Entity, error) {
	var rows []*entity.Entity
	for _, op := range sourceCreates(p.sib, key) {
		row, _, err := p.again(ctx, op, slices.Concat([]ChangeOp{op}, p.sib.patchesOf(op.Ref, op.Seq)))
		if err != nil {
			return nil, err
		}
		rows = append(rows, row)
	}
	return rows, nil
}

// sourceCreates returns the earlier creates of the source of key. For a named
// face only the last one counts: an earlier op deleted the ones before it.
func sourceCreates(sib siblings, key entity.RelationKey) []ChangeOp {
	created := sib.created(key.From, key.FromFace)
	if len(created) > 1 && !key.FromFace.IsImplicit() {
		created = created[len(created)-1:]
	}
	return created
}

// patched returns the stored row with the values the earlier patches give it.
func (p *opPlan) patched(ctx context.Context, row *entity.Entity) (*entity.Entity, error) {
	ops := p.sib.patchesOf(row.Ref(), 0)
	if len(ops) == 0 {
		return row, nil
	}
	patch := foldPatches(ops...)
	out := row.Clone()
	if out.Properties == nil {
		out.Properties = map[string]any{}
	}
	maps.Copy(out.Properties, patch.Properties)
	for _, name := range patch.MetaUnset {
		delete(out.Properties, name)
	}
	if patch.Content != nil {
		out.Content = *patch.Content
	}
	return out, p.m.deps.Computed.Evaluate(ctx, out)
}

func (p *opPlan) checkMeta(
	ctx context.Context, sources []acl.EdgeSource, relType string, set map[string]any,
) error {
	if len(set) == 0 {
		return nil
	}
	for _, src := range sources {
		if err := p.m.deps.FieldGate.CheckRelationMetaWrite(ctx, src, relType, set, nil); err != nil {
			return err
		}
	}
	return nil
}
