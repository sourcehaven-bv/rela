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

// warningDeletesRelations is the code of the warning that a proposed delete
// removes relations, and the entities it owns, along with the entity.
const warningDeletesRelations = "delete_takes_relations"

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
// returned them. A refusal has the error type the ordinary write
// gives, or [PlanRefusedError] for a conflict with an earlier op.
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

func (p *opPlan) create(ctx context.Context, op ChangeOp) (PlannedOp, error) {
	op.Generated = op.Ref.ID == ""
	e, warnings, err := p.candidate(ctx, op, "")
	if err != nil {
		return PlannedOp{}, err
	}
	op.Ref = e.Ref()
	op.Values = pickValues(e.Properties, slices.Collect(maps.Keys(op.Values))...)
	return PlannedOp{Op: op, Warnings: warnings}, nil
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

// requireFree refuses a row that exists or that an earlier op creates, and an
// id that another entity holds: in other case, or with another type. The store
// refuses the same on a create.
func (p *opPlan) requireFree(ctx context.Context, e *entity.Entity) error {
	headers, err := store.FamilyHeaders(ctx, p.m.deps.Store, e.ID)
	if err != nil {
		return err
	}
	taken := slices.ContainsFunc(headers, func(h store.EntityHeader) bool {
		return h.Face == e.Face || h.Type != e.Type
	})
	if len(headers) == 0 {
		if taken, err = p.m.deps.Store.IDTakenFolded(ctx, e.ID, ""); err != nil {
			return err
		}
	}
	if taken || p.plannedElsewhere(e) {
		return fmt.Errorf("%w: %s", ErrEntityAlreadyExists, entity.FormatStateRef(e.ID, e.Face))
	}
	return nil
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
	if i := slices.IndexFunc(p.sib.creates, func(c ChangeOp) bool { return c.Ref == op.Ref }); i >= 0 {
		return p.patchCreated(ctx, p.sib.creates[i], op)
	}
	if p.sib.gone(op.Ref.ID, op.Ref.Face) {
		return PlannedOp{}, errDeletedEarlier(op.Ref.ID)
	}
	id := entity.FormatStateRef(op.Ref.ID, op.Ref.Face)
	earlier := p.sib.patches[op.Ref]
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
	op.Type = created.Type
	earlier := slices.Concat([]ChangeOp{created}, p.sib.patches[created.Ref])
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
	if err := checkRowRefs(ctx, p.m, updated, stored, nil); err != nil {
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
		return PlannedOp{}, refusePlan("an earlier change in this proposal already touches %s; withdraw that first", id)
	}
	var rows []*entity.Entity
	var taken bool
	var err error
	if op.Ref.Face.IsImplicit() {
		rows, taken, err = p.familyDelete(ctx, id)
	} else {
		rows, taken, err = p.faceDelete(ctx, id, op.Ref.Face)
	}
	if err != nil {
		return PlannedOp{}, err
	}
	out := PlannedOp{Op: ChangeOp{Kind: ChangeDelete, Type: rows[0].Type, Ref: op.Ref}, BaseVersion: rowsVersion(rows)}
	if taken {
		out.Warnings = []entity.Warning{{
			Code: warningDeletesRelations, Detail: "the relations of " + id + " are deleted with it",
		}}
	}
	return out, nil
}

func (p *opPlan) familyDelete(ctx context.Context, id string) (rows []*entity.Entity, relations bool, err error) {
	st := p.m.deps.Store
	rows, err = familyRows(ctx, st, id)
	if err != nil {
		return nil, false, err
	}
	if len(rows) == 0 {
		return nil, false, fmt.Errorf("%w: %s", ErrEntityNotFound, id)
	}
	err = requireReadableRow(ctx, faceGateOf(p.m), id, rows)
	if err != nil {
		return nil, false, err
	}
	err = p.m.authorizeFamily(ctx, acl.OpDelete, id, rows, familyAuthorization{})
	if err != nil {
		return nil, false, err
	}
	incoming, err := collectIncidentRelations(ctx, st, id, store.DirectionIncoming)
	if err != nil {
		return nil, false, err
	}
	outgoing, err := collectIncidentRelations(ctx, st, id, store.DirectionOutgoing)
	if err != nil {
		return nil, false, err
	}
	if err := p.m.authorizeCascadeRelations(ctx, st, id, nil, incoming, outgoing); err != nil {
		return nil, false, err
	}
	if _, err := prepareOwnedDeletes(ctx, p.m, st, id, outgoing); err != nil {
		return nil, false, err
	}
	return rows, len(incoming)+len(outgoing) > 0, nil
}

func (p *opPlan) faceDelete(
	ctx context.Context, id string, face entity.Face,
) (rows []*entity.Entity, relations bool, err error) {
	st, gate := p.m.deps.Store, faceGateOf(p.m)
	row, err := readFaceToDelete(ctx, st, id, face)
	if err != nil {
		return nil, false, err
	}
	rows = []*entity.Entity{row}
	err = requireReadableRow(ctx, gate, id, rows)
	if err != nil {
		return nil, false, err
	}
	err = p.m.authorizeAndAudit(ctx, acl.WriteRequest{
		Op: acl.OpDelete, Subject: acl.NewEntitySubject(row.Type, id, face),
	})
	if err != nil {
		return nil, false, err
	}
	readable, err := readableSiblingFaces(ctx, gate, st, id, face)
	if err != nil {
		return nil, false, err
	}
	incoming, outgoing, _, _, err := faceDeleteEdges(ctx, st, id, face, readable)
	if err != nil {
		return nil, false, err
	}
	if err := p.m.authorizeCascadeRelations(ctx, st, id, nil, incoming, outgoing); err != nil {
		return nil, false, err
	}
	return rows, len(incoming)+len(outgoing) > 0, nil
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
	if err := p.requireOpenEdge(key); err != nil {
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
	return PlannedOp{Op: op, Needs: slices.Compact(needs)}, nil
}

func (p *opPlan) unrelate(ctx context.Context, op ChangeOp) (PlannedOp, error) {
	key := op.Relation
	if err := validTail(key.FromFace); err != nil {
		return PlannedOp{}, err
	}
	if err := p.requireOpenEdge(key); err != nil {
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

// requireOpenEdge refuses a relation that an earlier op adds or removes, and
// one whose ends an earlier op deletes.
func (p *opPlan) requireOpenEdge(key entity.RelationKey) error {
	switch {
	case p.sib.edges[key]:
		return refusePlan("an earlier change in this proposal already adds or removes this relation; withdraw that first")
	case p.sib.gone(key.From, key.FromFace):
		return errDeletedEarlier(key.From)
	case p.sib.gone(key.To, entity.ImplicitFace):
		return errDeletedEarlier(key.To)
	}
	return nil
}

func errDeletedEarlier(id string) error {
	return refusePlan("an earlier change in this proposal deletes %s; withdraw that first", id)
}

// relationSource looks up the source of a relation: the face that
// an earlier op creates when key names it, else a stored entity the caller can
// see, else the one the earlier creates in created make.
func (p *opPlan) relationSource(
	ctx context.Context, key entity.RelationKey,
) (source entityFamily, created []ChangeOp, err error) {
	created = p.sib.created(key.From, key.FromFace)
	if len(created) > 0 && !key.FromFace.IsImplicit() {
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
	for _, op := range p.sib.created(key.From, key.FromFace) {
		row, _, err := p.again(ctx, op, slices.Concat([]ChangeOp{op}, p.sib.patches[op.Ref]))
		if err != nil {
			return nil, err
		}
		rows = append(rows, row)
	}
	return rows, nil
}

// patched returns the stored row with the values the earlier patches give it.
func (p *opPlan) patched(ctx context.Context, row *entity.Entity) (*entity.Entity, error) {
	ops := p.sib.patches[row.Ref()]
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
