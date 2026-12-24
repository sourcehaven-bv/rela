package datamigration

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/metamodel"
	"github.com/Sourcehaven-BV/rela/internal/store"
)

// Step is one executable unit of a migration file. Every step MUST be
// idempotent by construction — a crashed run's recovery story is "run it
// again", so re-applying a step to already-transformed data is a no-op
// (rename fires only when the old key is present, map_values only maps old
// values, set_default only fills gaps, drops of absent data do nothing).
type Step interface {
	// Kind is the YAML key that declared the step (e.g. "rename_property").
	Kind() string
	// Target is a short human label for reports ("task.status → task.state").
	Target() string
	// Validate checks the step's targets against the migration's embedded
	// projections at parse time — a typo'd type or property is a parse
	// error, never a silent runtime no-op.
	Validate(from, to metamodel.ShapeProjection) error
	// Run executes the step. With x.Apply false it only counts what would
	// change.
	Run(ctx context.Context, x *Exec) (StepResult, error)
}

// StepResult reports one executed step.
type StepResult struct {
	Kind     string
	Target   string
	Affected int      // records that changed (or would change, in dry-run)
	Notes    []string // per-step anomalies: unmapped values, unconvertible values, conflicts
}

// parseStep decodes one `steps:` list element. Each element is a single-key
// mapping (`- rename_property: {...}`); the key selects the step type and
// the body decodes strictly (unknown fields are errors).
func parseStep(node *yaml.Node) (Step, error) {
	if node.Kind != yaml.MappingNode || len(node.Content) != 2 {
		return nil, errors.New("a step must be a single-key mapping like `rename_property: {...}`")
	}
	kind := node.Content[0].Value
	body := node.Content[1]

	var step Step
	switch kind {
	case "rename_property":
		step = &renamePropertyStep{}
	case "rename_entity_type":
		step = &renameEntityTypeStep{}
	case "rename_face":
		step = &renameFaceStep{}
	case "rename_relation_type":
		step = &renameRelationTypeStep{}
	case "reverse_relation":
		step = &reverseRelationStep{}
	case "map_values":
		step = &mapValuesStep{}
	case "migrate_face":
		step = &migrateFaceStep{}
	case "set_default":
		step = &setDefaultStep{}
	case "recompute_computed":
		step = &recomputeComputedStep{}
	case "assign_sequence":
		step = &assignSequenceStep{}
	case "convert":
		step = &convertStep{}
	case "canonicalize_dates":
		step = &canonicalizeDatesStep{}
	case "drop_property":
		step = &dropPropertyStep{}
	case "drop_entities":
		step = &dropEntitiesStep{}
	case "drop_relations":
		step = &dropRelationsStep{}
	case "lua":
		step = &luaStep{}
	default:
		return nil, fmt.Errorf("unknown step kind %q", kind)
	}
	if err := decodeStrict(body, step); err != nil {
		return nil, fmt.Errorf("%s: %w", kind, err)
	}
	if err := refuseManagedTargets(body); err != nil {
		return nil, fmt.Errorf("%s: %w", kind, err)
	}
	if kind == "rename_entity_type" {
		if err := refuseNullFilter(body); err != nil {
			return nil, fmt.Errorf("%s: %w", kind, err)
		}
	}
	return step, nil
}

// stepTargetKeys are the step fields that name an entity type, relation
// type or property.
var stepTargetKeys = map[string]bool{"entity": true, "from": true, "to": true, "type": true, "to_type": true}

// refuseManagedTargets refuses a step that names a rela-managed type or
// relation ([entity.IsManagedName]). A migration writes the store
// directly, and only the flow engine may write those (TKT-BC5G8RP). A
// wildcard step skips them instead; see forEachEntity.
func refuseManagedTargets(body *yaml.Node) error {
	if body.Kind != yaml.MappingNode {
		return nil
	}
	for i := 0; i+1 < len(body.Content); i += 2 {
		key, val := body.Content[i].Value, body.Content[i+1]
		if stepTargetKeys[key] && val.Kind == yaml.ScalarNode && entity.IsManagedName(val.Value) {
			return fmt.Errorf("%s: %q is managed by rela and cannot be migrated", key, val.Value)
		}
	}
	return nil
}

// refuseNullFilter refuses an empty `where:` or `ids:` key. YAML decodes it to
// nil, which would read as "no filter" and rename every entity of the type.
func refuseNullFilter(body *yaml.Node) error {
	if body.Kind != yaml.MappingNode {
		return nil
	}
	for i := 0; i+1 < len(body.Content); i += 2 {
		key, val := body.Content[i].Value, body.Content[i+1]
		if (key == "where" || key == "ids") && val.ShortTag() == "!!null" {
			return fmt.Errorf("%s: is empty; give a value or remove the key", key)
		}
	}
	return nil
}

// decodeStrict decodes a YAML node into dst rejecting unknown fields.
// yaml.Node.Decode does not honor KnownFields, so the node is re-encoded and
// decoded through a Decoder — the only strictness hook yaml.v3 offers.
func decodeStrict(node *yaml.Node, dst any) error {
	var buf strings.Builder
	enc := yaml.NewEncoder(&buf)
	if err := enc.Encode(node); err != nil {
		return err
	}
	_ = enc.Close()
	dec := yaml.NewDecoder(strings.NewReader(buf.String()))
	dec.KnownFields(true)
	return dec.Decode(dst)
}

// ---- shape lookup helpers (parse-time validation) ----

func entityInShape(p metamodel.ShapeProjection, typ string) bool {
	_, ok := p.Entities[typ]
	return ok
}

func entityPropInShape(p metamodel.ShapeProjection, typ, prop string) bool {
	es, ok := p.Entities[typ]
	if !ok {
		return false
	}
	_, ok = es.Properties[prop]
	return ok
}

// ---- rename_property ----

type renamePropertyStep struct {
	Entity string `yaml:"entity"`
	From   string `yaml:"from"`
	To     string `yaml:"to"`
}

func (s *renamePropertyStep) Kind() string   { return "rename_property" }
func (s *renamePropertyStep) Target() string { return s.Entity + "." + s.From + " → " + s.To }

func (s *renamePropertyStep) Validate(from, to metamodel.ShapeProjection) error {
	if s.Entity == "" || s.From == "" || s.To == "" {
		return errors.New("entity, from and to are required")
	}
	if !entityPropInShape(from, s.Entity, s.From) {
		return fmt.Errorf("property %s.%s is not in the from-schema", s.Entity, s.From)
	}
	if !entityPropInShape(to, s.Entity, s.To) {
		return fmt.Errorf("property %s.%s is not in the to-schema", s.Entity, s.To)
	}
	return nil
}

func (s *renamePropertyStep) Run(ctx context.Context, x *Exec) (StepResult, error) {
	res := StepResult{Kind: s.Kind(), Target: s.Target()}
	err := x.forEachEntity(ctx, s.Entity, func(e *entity.Entity) (bool, error) {
		v, has := e.Properties[s.From]
		if !has {
			return false, nil
		}
		if _, taken := e.Properties[s.To]; taken {
			// Both keys present: a rename in either direction would destroy
			// one of the two values, so touch NOTHING and surface the
			// conflict — the old key stays visible (and eventually GC-able
			// as orphaned drift) until a human decides. Idempotent: every
			// re-run reports the same conflict.
			res.Notes = append(res.Notes, fmt.Sprintf(
				"%s: both %q and %q are set — left untouched, resolve by hand", e.ID, s.From, s.To))
			return false, nil
		}
		e.Properties[s.To] = v
		delete(e.Properties, s.From)
		return true, nil
	}, &res)
	if err != nil {
		return res, err
	}
	return res, x.moveSequences(ctx, func(ctx context.Context, c store.SequenceCounter) error {
		return c.RenameProperty(ctx, s.Entity, s.From, s.To)
	})
}

// ---- rename_entity_type ----

type renameEntityTypeStep struct {
	From string `yaml:"from"`
	To   string `yaml:"to"`

	// Where and IDs select a subset of From (see renamesplit.go). Nil for
	// the plain rename of every entity.
	Where renameWhere `yaml:"where,omitempty"`
	IDs   []string    `yaml:"ids,omitempty"`

	// split is set by validateSplits when the file renames only part of From
	// in some step. toRelations is the to-schema's relation shapes, read in
	// Validate for the edge check of a split.
	split       bool
	toRelations map[string]metamodel.RelationShape
}

func (s *renameEntityTypeStep) Kind() string   { return "rename_entity_type" }
func (s *renameEntityTypeStep) Target() string { return s.From + " → " + s.To }

func (s *renameEntityTypeStep) Validate(from, to metamodel.ShapeProjection) error {
	if s.From == "" || s.To == "" {
		return errors.New("from and to are required")
	}
	if !entityInShape(from, s.From) {
		return fmt.Errorf("entity type %q is not in the from-schema", s.From)
	}
	if !entityInShape(to, s.To) {
		return fmt.Errorf("entity type %q is not in the to-schema", s.To)
	}
	// A rename keeps every row's FACE as well as its id — it is an in-place
	// type change, not a move between coordinates. So a destination declaring
	// a different face set strands every row whose face it does not declare:
	// the row keeps a coordinate the new type names nothing at, which is
	// exactly the shape `rela analyze states` reports as stranded data
	// (BUG-UA3BK3). Refusing here is cheap; both shapes carry Faces, and the
	// alternative is discovering it from an analysis run afterwards.
	if orphaned := facesNotIn(from, s.From, to, s.To); len(orphaned) > 0 {
		return fmt.Errorf(
			"entity type %q declares face(s) %s that %q does not, so renaming would leave "+
				"every row on one of them at a coordinate the new type names nothing at; "+
				"rename or migrate those faces first (`rename_face`, `migrate_face`)",
			s.From, strings.Join(orphaned, ", "), s.To)
	}
	if err := s.validateFilter(from); err != nil {
		return err
	}
	s.toRelations = to.Relations
	return nil
}

// facesNotIn returns the faces fromType declares that toType does not, sorted.
//
// Empty for the ordinary rename, where both sides declare the same set — and
// also where NEITHER declares any, which is the common flat-type rename.
func facesNotIn(from metamodel.ShapeProjection, fromType string,
	to metamodel.ShapeProjection, toType string,
) []string {
	dst := make(map[string]struct{}, len(to.Entities[toType].Faces))
	for _, f := range to.Entities[toType].Faces {
		dst[f] = struct{}{}
	}
	var orphaned []string
	for _, f := range from.Entities[fromType].Faces {
		if _, ok := dst[f]; !ok {
			orphaned = append(orphaned, f)
		}
	}
	slices.Sort(orphaned)
	return orphaned
}

func (s *renameEntityTypeStep) Run(ctx context.Context, x *Exec) (StepResult, error) {
	// A type rename keeps every entity ID, so this is an in-place update:
	// the store relocates the record (fsstore moves the file — the
	// type-change-on-update contract pinned in storetest), relations keep
	// their endpoints, and the version sweep captures the change as a
	// normal update on an unbroken lineage.
	if s.split {
		return s.runSplit(ctx, x)
	}
	res := StepResult{Kind: s.Kind(), Target: s.Target()}
	err := x.forEachEntity(ctx, s.From, func(e *entity.Entity) (bool, error) {
		e.Type = s.To
		return true, nil
	}, &res)
	if err != nil {
		return res, err
	}
	return res, x.moveSequences(ctx, func(ctx context.Context, c store.SequenceCounter) error {
		return c.RenameType(ctx, s.From, s.To, false)
	})
}

// ---- rename_face ----

type renameFaceStep struct {
	Entity string `yaml:"entity"`
	From   string `yaml:"from"`
	To     string `yaml:"to"`

	// Stored coordinates, resolved in Validate where both shapes are in hand.
	// Exec carries no projections, and resolving here rather than widening it
	// keeps the bare-face mapping next to the schemas that define it.
	fromStored string
	toStored   string
	scopes     relationScopes
}

func (s *renameFaceStep) Kind() string { return "rename_face" }
func (s *renameFaceStep) Target() string {
	return s.Entity + "." + s.From + " → " + s.To
}

func (s *renameFaceStep) Validate(from, to metamodel.ShapeProjection) error {
	if s.Entity == "" || s.From == "" || s.To == "" {
		return errors.New("entity, from and to are required")
	}
	if !faceInShape(from, s.Entity, s.From) {
		return fmt.Errorf("entity %q declares no face %q in the from-schema", s.Entity, s.From)
	}
	if !faceInShape(to, s.Entity, s.To) {
		return fmt.Errorf("entity %q declares no face %q in the to-schema", s.Entity, s.To)
	}
	// A face's declared name IS its stored coordinate (BUG-HC6I2T), so both
	// sides are the names the schemas declare. There is no bare-face case to
	// special-case: every face this step can name is a named row.
	s.fromStored = s.From
	s.toStored = s.To
	s.scopes = scopesOf(from, to)
	return nil
}

// Run moves every row at the old face to the new coordinate (TKT-O0A8FO).
//
// # Why this is not forEachEntity
//
// A face is a stored COORDINATE, and store.UpdateEntity addresses a row BY that
// coordinate — handing it an entity whose Face has been changed looks up the
// NEW coordinate, which does not exist yet, and returns not-found (verified
// against memstore). So unlike rename_entity_type, which really is an in-place
// field update, a face rename is a MOVE: create the row at the new coordinate,
// then delete the old one.
//
// Create-then-delete rather than delete-then-create, so a failure between the
// two leaves the data duplicated rather than destroyed. Re-running the
// migration then converges — a destination row holding the source's content
// counts as already moved, and only the source is deleted — which is the
// idempotence the engine requires of every step.
//
// A rename to the same name is a no-op in storage terms, and the step does
// nothing rather than deleting the row it just re-created.
func (s *renameFaceStep) Run(ctx context.Context, x *Exec) (StepResult, error) {
	res := StepResult{Kind: s.Kind(), Target: s.Target()}
	if s.fromStored == s.toStored {
		return res, nil
	}

	var moving []*entity.Entity
	q := store.EntityQuery{Type: s.Entity, Faces: store.AllFaces()}
	for e, err := range x.Store.ListEntities(ctx, q) {
		if err != nil {
			return res, err
		}
		if string(e.Face) == s.fromStored {
			moving = append(moving, e)
		}
	}
	res.Affected = len(moving)
	if !x.Apply {
		return res, nil
	}

	moves := make([]faceMove, 0, len(moving))
	for _, e := range moving {
		moves = append(moves, faceMove{e: e, to: s.toStored})
	}
	if err := captureMoves(ctx, x.Store, x.capture, moves, s.scopes); err != nil {
		return res, err
	}
	return res, applyMoves(ctx, x.Store, x.refs, moves, s.scopes)
}

// sameContent reports whether two rows carry the same type, properties and
// body — the test for "this destination row is the previous run's copy".
//
// Type is compared even though a family's rows share one by invariant. This
// answer decides whether [applyFaceMove] SKIPS the create and deletes the
// source anyway, so a false positive destroys a row without having copied it;
// the cost of the extra comparison is nothing against that.
func sameContent(a, b *entity.Entity) bool {
	return a.Type == b.Type && a.Content == b.Content &&
		reflect.DeepEqual(a.Properties, b.Properties)
}

// faceInShape reports whether a projection declares the named face for a type.
func faceInShape(p metamodel.ShapeProjection, typ, face string) bool {
	es, ok := p.Entities[typ]
	if !ok {
		return false
	}
	return slices.Contains(es.Faces, face)
}

// ---- migrate_face ----

// migrateFaceStep moves existing rows onto the face they belong to when a type
// gains its first faces (BUG-TMGWIN).
//
// # What the delta means
//
// A type with no faces stores its single state at the zero coordinate, which
// names no face. Declaring faces leaves every existing row sitting there:
// nothing moved and no value changed, so nothing looks wrong, and the rows
// belong to no declared face. That is why `faces_introduced` is
// needs-migration rather than drift — the store must not adopt the shape on
// its own, because only the operator knows which face the existing content
// became.
//
// # Why the mapping is exhaustive
//
// The step keys the move on an enum property's values, and Validate proves the
// mapping total over that property's declared value set using the migration
// file's own embedded projections (ShapeProjection carries every enum's values
// alongside each type's Faces, so this needs no live metamodel).
//
// The failure this prevents is not picking the wrong face. It is a value with
// no sensible destination in the new schema passing unnoticed, so its rows keep
// sitting at a coordinate that names nothing — invisible, and unrecoverable
// once the keying property is dropped in the same migration. Requiring every
// value to name a face turns that into an authoring error.
type migrateFaceStep struct {
	Entity   string            `yaml:"entity"`
	Property string            `yaml:"property"`
	Mapping  map[string]string `yaml:"mapping"`

	// The relation scopes, read in Validate where the shapes are in hand, as
	// renameFaceStep does.
	scopes relationScopes
}

func (s *migrateFaceStep) Kind() string { return "migrate_face" }

// resolvedSubject implements resolvingStep: faces_introduced's subject is the
// bare entity type name.
func (s *migrateFaceStep) resolvedSubject() string { return s.Entity }
func (s *migrateFaceStep) Target() string {
	return s.Entity + "." + s.Property + " → face"
}

// Validate proves the mapping total over the property's value set.
//
// The property is read from the FROM-shape: it holds the values the rows carry
// today, and the step is meant to run before that property is dropped. The
// faces come from the TO-shape, since those are the coordinates rows move to.
func (s *migrateFaceStep) Validate(from, to metamodel.ShapeProjection) error {
	if s.Entity == "" || s.Property == "" || len(s.Mapping) == 0 {
		return errors.New("entity, property and a non-empty mapping are required")
	}
	if !entityInShape(to, s.Entity) {
		return fmt.Errorf("entity %q is not in the to-schema", s.Entity)
	}
	es := to.Entities[s.Entity]
	if len(es.Faces) == 0 {
		return fmt.Errorf("entity %q declares no faces in the to-schema — there is nothing to migrate rows to",
			s.Entity)
	}
	if !entityPropInShape(from, s.Entity, s.Property) {
		return fmt.Errorf("property %s.%s is not in the from-schema — migrate_face reads the values rows "+
			"carry TODAY, so the property must exist before the migration", s.Entity, s.Property)
	}
	if ps := from.Entities[s.Entity].Properties[s.Property]; ps.List {
		// A row carrying several values at once has no single destination, and
		// Run reads the property as a string — so without this every row would
		// be reported as unmapped. Refuse the question rather than answer it
		// wrongly.
		return fmt.Errorf("property %s.%s is list-typed: a row holding several values has no single "+
			"face, so it cannot key a migration", s.Entity, s.Property)
	}

	values := enumValuesIn(from, s.Entity, s.Property)
	if len(values) == 0 {
		return fmt.Errorf("property %s.%s is not an enum in the from-schema (no declared value set), "+
			"so the mapping cannot be checked for completeness", s.Entity, s.Property)
	}

	for _, key := range slices.Sorted(maps.Keys(s.Mapping)) {
		if !slices.Contains(values, key) {
			return fmt.Errorf("mapping key %q is not a value of %s.%s (declared: %s)",
				key, s.Entity, s.Property, strings.Join(values, ", "))
		}
		if !slices.Contains(es.Faces, s.Mapping[key]) {
			return fmt.Errorf("mapping value %q is not a face declared on %q in the to-schema (declared: %s)",
				s.Mapping[key], s.Entity, strings.Join(es.Faces, ", "))
		}
	}

	var missing []string
	for _, v := range values {
		if _, ok := s.Mapping[v]; !ok {
			missing = append(missing, v)
		}
	}
	if len(missing) > 0 {
		return fmt.Errorf("mapping is not exhaustive: %s.%s value(s) %s have no face. Every value must "+
			"name the face its rows move to — rows left behind stay at the zero coordinate, which names "+
			"no face, and become unreachable once %s is dropped",
			s.Entity, s.Property, strings.Join(missing, ", "), s.Property)
	}
	s.scopes = scopesOf(from, to)
	return nil
}

// Run moves each row from the zero coordinate to the face its value maps to.
//
// A face is a stored COORDINATE, and store.UpdateEntity addresses a row BY that
// coordinate, so this cannot be an in-place field update the way
// rename_entity_type is: handing UpdateEntity a changed Face looks up a row that
// does not exist yet. It is a MOVE — create at the new coordinate, then delete
// the old — exactly as renameFaceStep.Run does.
//
// Create-then-delete rather than the reverse, so a failure between the two
// leaves the data duplicated rather than destroyed. Re-running then converges:
// a destination row holding the source's content counts as already moved and
// only the source is deleted, which is the idempotence the engine requires.
func (s *migrateFaceStep) Run(ctx context.Context, x *Exec) (StepResult, error) {
	res := StepResult{Kind: s.Kind(), Target: s.Target()}

	// The row move is shared with `rela migrate adopt-face` (TKT-FTOENU),
	// which repairs the same stranded rows outside a schema change. Only the
	// authorization differs — this path proved its mapping total against the
	// file's embedded projections in Validate — so which rows qualify, what an
	// occupied destination means and what makes a re-run converge are written
	// once, in adoptface.go.
	a := faceAdoption{entityType: s.Entity, property: s.Property, mapping: s.Mapping}
	plan, err := a.plan(ctx, x.Store)
	if err != nil {
		return res, err
	}
	// Validate proved the mapping total over the DECLARED value set, so a row
	// reported here carries a value outside it. The note describes what was
	// seen, not why: an earlier map_values or lua step in the same file can
	// produce it just as a stale stored value can.
	res.Notes = plan.notes(s.Property, x.ShowValues)
	res.Affected = len(plan.moves)
	if !x.Apply {
		return res, nil
	}
	if err := captureMoves(ctx, x.Store, x.capture, plan.moves, s.scopes); err != nil {
		return res, err
	}
	return res, plan.apply(ctx, x.Store, x.refs, s.scopes)
}

// faceMove is one row and the face it is headed for. Shared by everything that
// relocates rows between coordinates — the `migrate_face` and `rename_face`
// steps, and the `adopt-face` command through [adoptionPlan].
type faceMove struct {
	e  *entity.Entity
	to string
}

// applyMoves relocates every row in moves, batched through store.Tx.
//
// Each move is a CREATE at the target face followed by a DELETE of the source
// row, so a failure between the two leaves the family holding BOTH — the row
// duplicated rather than moved. A transaction makes the pair atomic where the
// backend can promise it (a transactional backend rolls back) and serializes it against other
// writers everywhere.
//
// On fs/mem there is no rollback, so a mid-batch failure leaves earlier moves
// applied AND the failing move half-applied (created at the target, not yet
// deleted at the source). The step is idempotent precisely so a re-run
// converges from there — [applyFaceMove]'s `alreadyMoved` path is what makes
// that the documented recovery rather than a repair job.
//
// Batched rather than one transaction over every move for the reason
// [updateBatchSize] gives: on pg a single graph-wide transaction stalls every
// other writer for its whole duration.
//
// Shared by every relocating caller rather than copied into each: they differ
// in which coordinate a row moves FROM and in what authorizes them, never in
// what a half-applied move leaves behind, so a second copy of this loop would
// be a second place to forget the transaction.
//
// Takes the store rather than the *Exec the steps hold: `adopt-face` runs the
// same moves outside a migration and so has no Exec to hand over.
func applyMoves(
	ctx context.Context, st store.Store, refs sideRefs, moves []faceMove, scopes relationScopes,
) error {
	threads := refs.comments
	for start := 0; start < len(moves); start += updateBatchSize {
		batch := moves[start:min(start+updateBatchSize, len(moves))]
		// Refuse a collision before any thread moves: FaceMoved would merge
		// the thread into the thread of a DIFFERENT row at the destination,
		// whose readers would then see remarks about content they may not be
		// allowed to read. applyFaceMove checks again inside the transaction.
		if threads != nil {
			for _, m := range batch {
				if _, err := destinationHolds(ctx, st, m.e, m.to); err != nil {
					return err
				}
			}
		}
		if err := moveThreads(ctx, threads, batch); err != nil {
			return err
		}
		if err := refs.movesPlanned(ctx, batch); err != nil {
			return err
		}
		err := st.Tx(ctx, func(s store.Store) error {
			txCtx := store.ContextInTx(ctx)
			for _, m := range batch {
				if err := applyFaceMove(txCtx, s, m.e, m.to, scopes); err != nil {
					return err
				}
			}
			return nil
		})
		if err != nil {
			err = errors.Join(err, refs.batchFailed(ctx, st, batch))
			if threads != nil {
				return fmt.Errorf("%w (the comment threads of this batch already moved; "+
					"re-run to move the rows after them)", err)
			}
			return err
		}
		if err := refs.rowsMoved(ctx, batch); err != nil {
			return err
		}
		// Again after the commit, for a comment posted at the old face while
		// the batch ran. A re-run no longer lists these rows, so this is the
		// last chance to move it. FaceMoved finds an empty source otherwise.
		if err := moveThreads(ctx, threads, batch); err != nil {
			return err
		}
	}
	return nil
}

// moveThreads moves the comment threads of a batch of rows to the faces those
// rows are about to move to (BUG-6OZBP9). No-op without a comment service.
//
// Runs BEFORE the batch's row transaction, never after it. A re-run finds its
// work by listing rows still at the source face, so once a row has moved it is
// never listed again: a crash between a committed row move and a later thread
// move would strand the thread for good. Moving the thread first means a
// re-run that redoes the rows also redoes the threads, and FaceMoved is
// idempotent. The thread is outside the store transaction either way, because
// comments are a separate store; if the row move then fails, the thread waits
// at the destination face until the re-run puts the row there.
//
// The collision pre-check in applyMoves runs outside the row transaction, so
// a user creating the destination face between the check and the move can
// still receive the thread. The window is one read; the check inside the
// transaction then refuses the row move and the error names it.
func moveThreads(ctx context.Context, threads CommentThreads, batch []faceMove) error {
	if threads == nil {
		return nil
	}
	for _, m := range batch {
		if err := threads.FaceMoved(ctx, m.e.Type, m.e.ID, m.e.Face, entity.Face(m.to)); err != nil {
			return fmt.Errorf("%s: move comment thread from face %q to %q: %w", m.e.ID, m.e.Face, m.to, err)
		}
	}
	return nil
}

// destinationHolds reports whether the row's copy already sits at face `to`,
// which means a previous run finished this move. A destination row with
// different content is a genuine collision and is refused with the id named.
func destinationHolds(ctx context.Context, s store.Store, e *entity.Entity, to string) (bool, error) {
	existing, err := s.GetEntity(ctx, entity.Ref{ID: e.ID, Face: entity.Face(to)})
	if errors.Is(err, store.ErrNotFound) {
		return false, nil
	}
	if err != nil {
		// Not "absent": the pre-check in applyMoves relies on this answer to
		// keep a thread out of another row's thread.
		return false, fmt.Errorf("%s: read the destination row at face %q: %w", e.ID, to, err)
	}
	if !sameContent(existing, e) {
		return false, fmt.Errorf(
			"%s: cannot move face %q to %q — a row already exists at the destination with "+
				"different content; drop or merge it first, or this move would destroy one "+
				"of the two", e.ID, e.Face, to)
	}
	return true, nil
}

// applyFaceMove relocates one row from its current face to `to`.
//
// Idempotent, and that is load-bearing: fs/mem give no rollback, so a batch
// that fails part-way leaves earlier moves applied and a re-run has to skip
// them rather than collide. A destination row holding identical content is the
// previous run's copy and the move is finished; anything else is a genuine
// collision that would destroy one of two distinct rows, so it is refused with
// the id named — same contract as rename_face.
//
// The row's outgoing edges move with it (BUG-TOX8U4), each to the tail its
// scope gives it (see [plannedEdgeMoves]): the create copies content, not
// edges. They are moved BEFORE the source row is deleted. On fs/mem a failure
// is not rolled back and a re-run finds rows by scanning, so while the source
// row stands a re-run moves whatever the failed run did not (GitHub #1628).
// Every clash is checked before this row's first write, so a refused move
// writes nothing for this row.
//
// `s` is the transaction view, never the outer store: writing through the
// outer store from inside Tx deadlocks on fs/mem and bypasses the transaction
// on pg.
func applyFaceMove(ctx context.Context, s store.Store, e *entity.Entity, to string, scopes relationScopes) error {
	dest := entity.Face(to)
	alreadyMoved, err := destinationHolds(ctx, s, e, to)
	if err != nil {
		return err
	}
	edges, err := plannedEdgeMoves(ctx, s, e, dest, scopes)
	if err != nil {
		return err
	}
	pending, err := uncarriedEdges(ctx, s, e.ID, edges)
	if err != nil {
		return err
	}

	if !alreadyMoved {
		moved := *e
		moved.Face = dest
		if err = s.CreateEntity(ctx, &moved); err != nil {
			return fmt.Errorf("%s: create at face %q: %w", e.ID, to, err)
		}
	}
	for _, m := range pending {
		if _, err = s.CreateRelation(ctx, m.key(), &store.RelationData{
			Properties: m.rel.Properties,
			Content:    m.rel.Content,
		}); err != nil {
			return fmt.Errorf("%s: move relation %q to %q onto tail %q: %w",
				e.ID, m.rel.Type, m.rel.To, m.to, err)
		}
	}
	for _, m := range edges {
		if err = s.DeleteRelation(ctx, m.rel.Identity()); err != nil && !errors.Is(err, store.ErrNotFound) {
			return fmt.Errorf("%s: remove relation %q to %q from face %q: %w",
				e.ID, m.rel.Type, m.rel.To, e.Face, err)
		}
	}
	// An edge written to the source tail after the list above was never
	// moved. Check before the delete, so nothing is destroyed on any backend.
	left, err := plannedEdgeMoves(ctx, s, e, dest, scopes)
	if err != nil {
		return err
	}
	if len(left) > 0 {
		return fmt.Errorf("%s: relation %q to %q appeared on face %q during the move and was not moved",
			e.ID, left[0].rel.Type, left[0].rel.To, e.Face)
	}
	del, err := s.DeleteFace(ctx, entity.Ref{ID: e.ID, Face: e.Face})
	if err != nil {
		return fmt.Errorf("%s: remove the source row at face %q: %w", e.ID, e.Face, err)
	}
	if len(del.DeletedRelations) > 0 {
		r := del.DeletedRelations[0]
		return fmt.Errorf("%s: removing face %q also removed relation %q to %q, "+
			"which the move did not carry", e.ID, e.Face, r.Type, r.To)
	}
	return nil
}

// edgeMove is one outgoing edge of a moving row and the tail it moves to.
type edgeMove struct {
	rel *entity.Relation
	to  entity.Face
}

// key is the edge's key at its new tail.
func (m edgeMove) key() entity.RelationKey {
	k := m.rel.Identity()
	k.FromFace = m.to
	return k
}

// errScopesUnknown refuses a face move whose migration file cannot say which
// relation types are content-scoped.
var errScopesUnknown = errors.New("relation scopes unknown")

// plannedEdgeMoves lists the outgoing edges on e's tail that a move of e to
// dest must relocate, each with its target tail.
//
// A content-scoped edge belongs to the row, so it goes to dest. An
// identity-scoped edge belongs to the entity, so it goes to the zero tail.
// From the implicit row that is where it already is, and the store keeps it
// when the row is deleted (see store.EntityWriter.DeleteFace). From a named
// face it is an edge an earlier move put there by mistake, and this puts it
// back.
func plannedEdgeMoves(
	ctx context.Context, s store.Store, e *entity.Entity, dest entity.Face, scopes relationScopes,
) ([]edgeMove, error) {
	from := e.Face
	var out []edgeMove
	for rel, err := range s.ListRelations(ctx, store.RelationQuery{
		EntityID: e.ID, Direction: store.DirectionOutgoing, FromFace: &from,
	}) {
		if err != nil {
			return nil, fmt.Errorf("%s: list the relations of face %q: %w", e.ID, from, err)
		}
		if !scopes.known {
			return nil, fmt.Errorf("%s: %w: the migration file predates relation scopes, so it cannot "+
				"tell which of the row's relations belong to the face; regenerate it with "+
				"`rela migrate gen`", e.ID, errScopesUnknown)
		}
		target := entity.ImplicitFace
		if scopes.content[rel.Type] {
			target = dest
		}
		if target == from {
			continue
		}
		out = append(out, edgeMove{rel: rel, to: target})
	}
	return out, nil
}

// uncarriedEdges returns the edges not yet present at their target tail.
//
// An edge already there with the same data is a previous run's copy. One with
// different data is a distinct edge, and the move is refused rather than let
// it destroy one of the two.
func uncarriedEdges(ctx context.Context, s store.Store, id string, edges []edgeMove) ([]edgeMove, error) {
	var pending []edgeMove
	for _, m := range edges {
		existing, err := s.GetRelation(ctx, m.key())
		switch {
		case err == nil:
			if !sameRelationData(existing, m.rel) {
				return nil, fmt.Errorf("%s: %w: relation %q to %q already exists on tail %q with different "+
					"data; drop or merge it first", id, errEdgeClash, m.rel.Type, m.rel.To, m.to)
			}
		case errors.Is(err, store.ErrNotFound):
			pending = append(pending, m)
		default:
			return nil, fmt.Errorf("%s: read relation %q to %q on tail %q: %w", id, m.rel.Type, m.rel.To, m.to, err)
		}
	}
	return pending, nil
}

// errEdgeClash refuses a face move whose target tail already holds a
// different edge with the same key.
var errEdgeClash = errors.New("cannot move an edge over a different one")

// sameRelationData reports whether two edges carry the same data. It is the
// edge counterpart of [sameContent].
func sameRelationData(a, b *entity.Relation) bool {
	return a.Content == b.Content && reflect.DeepEqual(a.Properties, b.Properties)
}

// captureMoves records, before the moves run, a delete version for every row
// the moves remove and for every edge whose key they change. The sweep cannot
// reconstruct a deleted row, so the capture is synchronous, as for every other
// migration delete. A nil capturer records nothing.
//
// It reads through st outside any transaction, like the adopt-face capture it
// generalizes, so a move that then fails leaves a delete version for a row
// that still exists. That is the accepted cost of capturing before the write.
func captureMoves(
	ctx context.Context, st store.Store, c *capturer, moves []faceMove, scopes relationScopes,
) error {
	if c == nil {
		return nil
	}
	for _, m := range moves {
		edges, err := plannedEdgeMoves(ctx, st, m.e, entity.Face(m.to), scopes)
		if err != nil {
			return err
		}
		if err := c.entityDelete(ctx, m.e); err != nil {
			return err
		}
		for _, em := range edges {
			if err := c.relationDelete(ctx, em.rel); err != nil {
				return err
			}
		}
	}
	return nil
}

// relationScopes says which relation types are content-scoped. Every other
// type is identity-scoped, the metamodel default. known is false for a
// migration file whose projection predates relation scopes.
type relationScopes struct {
	content map[string]bool
	known   bool
}

// scopesOf reads the content-scoped relation types from a migration file's
// projections. A type is looked up in both, so a step that runs before a
// rename_relation_type in the same file still finds the old name. A rename
// across scopes is refused, so the union cannot disagree.
func scopesOf(from, to metamodel.ShapeProjection) relationScopes {
	out := relationScopes{content: map[string]bool{}, known: to.RelationScopes}
	for _, p := range []metamodel.ShapeProjection{from, to} {
		if !p.RelationScopes {
			continue
		}
		for name, r := range p.Relations {
			if r.Scope.IsContent() {
				out.content[name] = true
			}
		}
	}
	return out
}

// scopesOfMeta reads the content-scoped relation types from a live metamodel.
func scopesOfMeta(m *metamodel.Metamodel) relationScopes {
	out := relationScopes{content: map[string]bool{}, known: true}
	for name, r := range m.Relations {
		if r.Scope.IsContent() {
			out.content[name] = true
		}
	}
	return out
}

// enumValuesIn returns the declared value set of an entity property, whether it
// is an inline `values:` list or a named custom type. Empty when the property
// is not an enum — ShapeProjection carries both forms precisely so a migration
// file can answer this without a live metamodel.
func enumValuesIn(p metamodel.ShapeProjection, typ, prop string) []string {
	es, ok := p.Entities[typ]
	if !ok {
		return nil
	}
	ps, ok := es.Properties[prop]
	if !ok {
		return nil
	}
	// Cloned: the projection is shared (one value is handed to every assembled
	// Services), so handing a caller a live handle into it invites an aliasing
	// bug for no gain at this call volume.
	if len(ps.Values) > 0 {
		return slices.Clone(ps.Values)
	}
	return slices.Clone(p.Types[ps.Type])
}

// ---- rename_relation_type ----

// renameRelationTypeStep moves every edge of one relation type to another,
// keeping each edge's tail. The tail is copied verbatim, so Validate refuses
// a rename between a content-scoped and an identity-scoped type: the copied
// tails would be ones the new type does not expect.
type renameRelationTypeStep struct {
	From string `yaml:"from"`
	To   string `yaml:"to"`
}

func (s *renameRelationTypeStep) Kind() string   { return "rename_relation_type" }
func (s *renameRelationTypeStep) Target() string { return s.From + " → " + s.To }

func (s *renameRelationTypeStep) Validate(from, to metamodel.ShapeProjection) error {
	if s.From == "" || s.To == "" {
		return errors.New("from and to are required")
	}
	fromRel, ok := from.Relations[s.From]
	if !ok {
		return fmt.Errorf("relation type %q is not in the from-schema", s.From)
	}
	toRel, ok := to.Relations[s.To]
	if !ok {
		return fmt.Errorf("relation type %q is not in the to-schema", s.To)
	}
	// A projection recorded before scopes joined the shape cannot tell, so
	// the check needs both sides to record them.
	if from.RelationScopes && to.RelationScopes && fromRel.Scope.IsContent() != toRel.Scope.IsContent() {
		return fmt.Errorf("relation type %q is %s-scoped and %q is %s-scoped: a rename copies "+
			"each edge's tail, which the new scope does not expect. Rename between types of the "+
			"same scope, and change the scope as a separate schema edit; the stored tails then "+
			"need a data migration that rewrites them, which no declarative step performs yet",
			s.From, scopeWord(fromRel.Scope), s.To, scopeWord(toRel.Scope))
	}
	return nil
}

// scopeWord names a relation scope for a message.
func scopeWord(s metamodel.RelationScope) string {
	if s.IsContent() {
		return "content"
	}
	return "identity"
}

func (s *renameRelationTypeStep) Run(ctx context.Context, x *Exec) (StepResult, error) {
	// A relation's type is part of its identity triple, so this is
	// necessarily recreate-then-delete per relation (idempotent: a re-run
	// finds no relations of the old type). On pg the old lifetime's history
	// is closed with a synchronous delete capture; the new triple starts a
	// fresh lineage — a known, documented cost of relation-type renames.
	res := StepResult{Kind: s.Kind(), Target: s.Target()}
	rels, err := collectRelations(ctx, x.Store, s.From)
	if err != nil {
		return res, err
	}
	res.Affected = len(rels)
	if !x.Apply {
		return res, nil
	}
	for _, r := range rels {
		data := &store.RelationData{Properties: r.Properties, Content: r.Content}
		renamed := r.Identity()
		renamed.Type = s.To
		if _, err := x.Store.CreateRelation(ctx, renamed, data); err != nil {
			if !errors.Is(err, store.ErrConflict) {
				return res, fmt.Errorf("create %s--%s--%s: %w", r.From, s.To, r.To, err)
			}
			// Already created by a prior (crashed) run — fall through to delete.
		}
		if err := x.captureRelationDelete(ctx, r); err != nil {
			return res, err
		}
		if err := x.Store.DeleteRelation(ctx, r.Identity()); err != nil && !errors.Is(err, store.ErrNotFound) {
			return res, fmt.Errorf("delete %s--%s--%s: %w", r.From, s.From, r.To, err)
		}
	}
	return res, nil
}

// ---- map_values ----

type mapValuesStep struct {
	Entity   string            `yaml:"entity"`
	Property string            `yaml:"property"`
	Mapping  map[string]string `yaml:"mapping"`
}

func (s *mapValuesStep) Kind() string   { return "map_values" }
func (s *mapValuesStep) Target() string { return s.Entity + "." + s.Property }

func (s *mapValuesStep) Validate(_, to metamodel.ShapeProjection) error {
	if s.Entity == "" || s.Property == "" || len(s.Mapping) == 0 {
		return errors.New("entity, property and a non-empty mapping are required")
	}
	// The property must exist in the to-schema (values are being mapped
	// INTO the new value set); it may be absent from the from-schema when
	// the step follows a rename_property in the same file.
	if !entityPropInShape(to, s.Entity, s.Property) {
		return fmt.Errorf("property %s.%s is not in the to-schema", s.Entity, s.Property)
	}
	return nil
}

func (s *mapValuesStep) Run(ctx context.Context, x *Exec) (StepResult, error) {
	res := StepResult{Kind: s.Kind(), Target: s.Target()}
	err := x.forEachEntity(ctx, s.Entity, func(e *entity.Entity) (bool, error) {
		v, has := e.Properties[s.Property]
		if !has {
			return false, nil
		}
		switch val := v.(type) {
		case string:
			if mapped, ok := s.Mapping[val]; ok {
				e.Properties[s.Property] = mapped
				return true, nil
			}
		case []any:
			changed := false
			out := make([]any, len(val))
			for i, item := range val {
				out[i] = item
				if str, ok := item.(string); ok {
					if mapped, ok := s.Mapping[str]; ok {
						out[i] = mapped
						changed = true
					}
				}
			}
			if changed {
				e.Properties[s.Property] = out
				return true, nil
			}
		}
		return false, nil
	}, &res)
	return res, err
}

// ---- set_default ----

type setDefaultStep struct {
	Entity   string `yaml:"entity"`
	Property string `yaml:"property"`
	Value    string `yaml:"value"`
	// OnlyMissing (default true) fills only entities without a value. An
	// explicit false overwrites every entity — reviewable in the file, but
	// rarely what a backfill wants.
	OnlyMissing *bool `yaml:"only_missing,omitempty"`
}

func (s *setDefaultStep) Kind() string   { return "set_default" }
func (s *setDefaultStep) Target() string { return s.Entity + "." + s.Property }

func (s *setDefaultStep) onlyMissing() bool { return s.OnlyMissing == nil || *s.OnlyMissing }

func (s *setDefaultStep) Validate(_, to metamodel.ShapeProjection) error {
	if s.Entity == "" || s.Property == "" || s.Value == "" {
		return errors.New("entity, property and value are required")
	}
	if !entityPropInShape(to, s.Entity, s.Property) {
		return fmt.Errorf("property %s.%s is not in the to-schema", s.Entity, s.Property)
	}
	return nil
}

func (s *setDefaultStep) Run(ctx context.Context, x *Exec) (StepResult, error) {
	res := StepResult{Kind: s.Kind(), Target: s.Target()}
	err := x.forEachEntity(ctx, s.Entity, func(e *entity.Entity) (bool, error) {
		cur, has := e.Properties[s.Property]
		if s.onlyMissing() && has && !isEmptyValue(cur) {
			return false, nil
		}
		if has && cur == s.Value {
			return false, nil
		}
		if e.Properties == nil {
			e.Properties = map[string]any{}
		}
		e.Properties[s.Property] = s.Value
		return true, nil
	}, &res)
	return res, err
}

// ---- recompute_computed ----

// recomputeComputedStep deliberately targets an entity type, not one
// property. Re-evaluating the complete graph is what keeps both dependencies
// and downstream computed properties coherent after any expression changes.
type recomputeComputedStep struct {
	Entity string `yaml:"entity"`
}

func (s *recomputeComputedStep) Kind() string   { return "recompute_computed" }
func (s *recomputeComputedStep) Target() string { return s.Entity }

func (s *recomputeComputedStep) Validate(_, to metamodel.ShapeProjection) error {
	if s.Entity == "" {
		return errors.New("entity is required")
	}
	shape, ok := to.Entities[s.Entity]
	if !ok {
		return fmt.Errorf("entity type %q is not in the to-schema", s.Entity)
	}
	for _, prop := range shape.Properties {
		if prop.Computed != "" {
			return nil
		}
	}
	return fmt.Errorf("entity type %q has no computed properties in the to-schema", s.Entity)
}

func (s *recomputeComputedStep) Run(ctx context.Context, x *Exec) (StepResult, error) {
	res := StepResult{Kind: s.Kind(), Target: s.Target()}
	if x.Computed == nil {
		return res, errors.New("computed property evaluator is not configured")
	}
	err := x.forEachEntity(ctx, s.Entity, func(e *entity.Entity) (bool, error) {
		before := maps.Clone(e.Properties)
		if err := x.Computed.Evaluate(ctx, e); err != nil {
			return false, x.computedError(ctx, err)
		}
		return !reflect.DeepEqual(before, e.Properties), nil
	}, &res)
	return res, err
}

// ---- convert ----

type convertStep struct {
	Entity   string `yaml:"entity"`
	Property string `yaml:"property"`
	ToType   string `yaml:"to_type"`
	// FromFormat/ToFormat override date layout detection/output (Go layouts).
	FromFormat string `yaml:"from_format,omitempty"`
	ToFormat   string `yaml:"to_format,omitempty"`

	// toList/fromList are resolved from the projections at Validate time so
	// Run can restructure scalar↔list without re-consulting the schema.
	toList bool
}

func (s *convertStep) Kind() string { return "convert" }
func (s *convertStep) Target() string {
	return fmt.Sprintf("%s.%s → %s", s.Entity, s.Property, s.ToType)
}

func (s *convertStep) Validate(_, to metamodel.ShapeProjection) error {
	if s.Entity == "" || s.Property == "" || s.ToType == "" {
		return errors.New("entity, property and to_type are required")
	}
	es, ok := to.Entities[s.Entity]
	if !ok {
		return fmt.Errorf("entity type %q is not in the to-schema", s.Entity)
	}
	ps, ok := es.Properties[s.Property]
	if !ok {
		return fmt.Errorf("property %s.%s is not in the to-schema", s.Entity, s.Property)
	}
	s.toList = ps.List
	if s.ToFormat == "" {
		s.ToFormat = ps.Format
	}
	switch s.ToType {
	case "string", "integer", "decimal", "boolean", "date", "datetime":
	default:
		return fmt.Errorf("no built-in coercion to %q (use a lua step)", s.ToType)
	}
	return nil
}

func (s *convertStep) Run(ctx context.Context, x *Exec) (StepResult, error) {
	res := StepResult{Kind: s.Kind(), Target: s.Target()}
	err := x.forEachEntity(ctx, s.Entity, func(e *entity.Entity) (bool, error) {
		v, has := e.Properties[s.Property]
		if !has || v == nil {
			return false, nil
		}
		converted, changed, note := s.convertValue(x, v)
		if note != "" {
			res.Notes = append(res.Notes, fmt.Sprintf("%s: %s", e.ID, note))
		}
		if !changed {
			return false, nil
		}
		e.Properties[s.Property] = converted
		return true, nil
	}, &res)
	return res, err
}

// convertValue coerces one stored value. Unconvertible values are LEFT IN
// PLACE with a note — a migration never destroys data it cannot transform.
func (s *convertStep) convertValue(x *Exec, v any) (out any, changed bool, note string) {
	// Restructure list-ness first, then coerce each scalar.
	items, wasList := v.([]any)
	if !wasList {
		items = []any{v}
	}
	converted := make([]any, 0, len(items))
	anyChanged := wasList != s.toList
	for _, item := range items {
		c, ok := coerceScalar(item, s.ToType, s.FromFormat, s.ToFormat)
		if !ok {
			return v, false, fmt.Sprintf("cannot convert %s to %s — left unchanged", x.valueText(item), s.ToType)
		}
		if c != item {
			anyChanged = true
		}
		converted = append(converted, c)
	}
	if !anyChanged {
		return v, false, ""
	}
	if s.toList {
		return converted, true, ""
	}
	if len(converted) == 1 {
		return converted[0], true, ""
	}
	return v, false, fmt.Sprintf("value has %d elements but the target is scalar — left unchanged", len(converted))
}

// commonDateLayouts are tried in order when no from_format is declared.
var commonDateLayouts = []string{
	metamodel.DefaultDateFormat, time.RFC3339, "02-01-2006", "01/02/2006", "2006/01/02", "Jan 2, 2006",
}

func coerceScalar(v any, toType, fromFormat, toFormat string) (any, bool) {
	switch toType {
	case "string":
		switch val := v.(type) {
		case string:
			return val, true
		case bool:
			return strconv.FormatBool(val), true
		case int, int64, float64:
			return fmt.Sprintf("%v", val), true
		}
	case "integer":
		return coerceInteger(v)
	case "decimal":
		return coerceDecimal(v)
	case "boolean":
		return coerceBoolean(v)
	case "date", "datetime":
		return coerceDate(v, toType, fromFormat, toFormat)
	}
	return nil, false
}

func coerceInteger(v any) (any, bool) {
	switch val := v.(type) {
	case int:
		return val, true
	case int64:
		return int(val), true
	case float64:
		if val == float64(int(val)) {
			return int(val), true
		}
	case string:
		if n, err := strconv.Atoi(strings.TrimSpace(val)); err == nil {
			return n, true
		}
	}
	return nil, false
}

// coerceDecimal converts to decimal text (see metamodel.PropertyTypeDecimal).
// A string is trimmed and must already be decimal notation.
func coerceDecimal(v any) (any, bool) {
	if s, ok := v.(string); ok {
		v = strings.TrimSpace(s)
	}
	text, err := metamodel.DecimalText(v)
	if err != nil {
		return nil, false
	}
	return text, true
}

func coerceBoolean(v any) (any, bool) {
	switch val := v.(type) {
	case bool:
		return val, true
	case string:
		switch strings.ToLower(strings.TrimSpace(val)) {
		case "true", "yes", "1":
			return true, true
		case "false", "no", "0":
			return false, true
		}
	}
	return nil, false
}

func coerceDate(v any, toType, fromFormat, toFormat string) (any, bool) {
	str, ok := v.(string)
	if !ok {
		return nil, false
	}
	str = strings.TrimSpace(str)
	layouts := commonDateLayouts
	if fromFormat != "" {
		layouts = []string{fromFormat}
	}
	for _, layout := range layouts {
		t, err := time.Parse(layout, str)
		if err != nil {
			continue
		}
		out := toFormat
		if out == "" {
			if toType == "datetime" {
				out = metamodel.DefaultDatetimeFormat
			} else {
				out = metamodel.DefaultDateFormat
			}
		}
		return t.Format(out), true
	}
	return nil, false
}

// ---- drop_property ----

type dropPropertyStep struct {
	Entity   string `yaml:"entity"`
	Property string `yaml:"property"`
}

func (s *dropPropertyStep) Kind() string   { return "drop_property" }
func (s *dropPropertyStep) Target() string { return s.Entity + "." + s.Property }

func (s *dropPropertyStep) Validate(_, to metamodel.ShapeProjection) error {
	if s.Entity == "" || s.Property == "" {
		return errors.New("entity and property are required")
	}
	if entityPropInShape(to, s.Entity, s.Property) {
		return fmt.Errorf("property %s.%s still exists in the to-schema — dropping it would erase live data", s.Entity, s.Property)
	}
	return nil
}

func (s *dropPropertyStep) Run(ctx context.Context, x *Exec) (StepResult, error) {
	res := StepResult{Kind: s.Kind(), Target: s.Target()}
	err := x.forEachEntity(ctx, s.Entity, func(e *entity.Entity) (bool, error) {
		if _, has := e.Properties[s.Property]; !has {
			return false, nil
		}
		delete(e.Properties, s.Property)
		return true, nil
	}, &res)
	return res, err
}

// ---- drop_entities ----

type dropEntitiesStep struct {
	Type string `yaml:"type"`
}

func (s *dropEntitiesStep) Kind() string   { return "drop_entities" }
func (s *dropEntitiesStep) Target() string { return s.Type }

func (s *dropEntitiesStep) Validate(_, to metamodel.ShapeProjection) error {
	if s.Type == "" {
		return errors.New("type is required")
	}
	if entityInShape(to, s.Type) {
		return fmt.Errorf("entity type %q still exists in the to-schema — only types unknown to the new schema may be dropped", s.Type)
	}
	return nil
}

func (s *dropEntitiesStep) Run(ctx context.Context, x *Exec) (StepResult, error) {
	res := StepResult{Kind: s.Kind(), Target: s.Target()}
	ids, faces, err := collectEntityFaces(ctx, x.Store, s.Type)
	if err != nil {
		return res, err
	}
	res.Affected = len(ids)
	if !x.Apply {
		return res, nil
	}
	for _, id := range ids {
		// Capture every face BEFORE the delete: the rows are gone afterwards
		// and no sweep can reconstruct them (amendment A1). A row a prior
		// crashed run already deleted is not listed, so it is not captured
		// twice.
		for _, e := range faces[id] {
			if capErr := x.captureEntityDelete(ctx, e); capErr != nil {
				return res, capErr
			}
		}
		// Before the delete, like the capture above: once the rows are gone a
		// re-run no longer lists this id, so a thread left behind by a crash
		// here could never be found again.
		if tErr := x.dropThreads(ctx, id); tErr != nil {
			return res, tErr
		}
		del, err := x.Store.DeleteFamily(ctx, id, true)
		if err != nil {
			if errors.Is(err, store.ErrNotFound) {
				continue
			}
			// A FAILED cascade still leaves relations off disk: the store
			// reports what it managed to remove ALONGSIDE the error, and
			// those rows are gone whether or not this step continues. Capture
			// them before returning, or the migration's audit trail denies a
			// deletion that really happened (TKT-A23L87) -- the same omission
			// this ticket fixes on the entitymanager paths.
			captureCascaded(ctx, x, del, &res)
			return res, err
		}
		captureCascaded(ctx, x, del, &res)
		if err := x.refs.entityDropped(ctx, id); err != nil {
			return res, err
		}
		// Again after the delete: the migration lock does not hold off a
		// live comment write, and one posted while the row was still
		// readable would otherwise outlive it and pass to the next entity
		// that takes this id.
		if tErr := x.dropThreads(ctx, id); tErr != nil {
			return res, tErr
		}
	}
	return res, nil
}

// captureCascaded records the relations a cascade delete removed, on both the
// success and the failure path -- the store reports what came off disk either
// way, and a partially failed cascade is exactly when the audit trail matters
// most (TKT-A23L87).
//
// Capture is best-effort: a failure appends to res.Notes rather than replacing
// the caller's error, because when this runs on the failure path the cascade
// error is the one worth surfacing.
//
// del is nil when the store failed before removing anything, and on a backend
// whose Tx rolls the whole cascade back; both are a no-op.
func captureCascaded(ctx context.Context, x *Exec, del *store.DeleteResult, res *StepResult) {
	if del == nil {
		return
	}
	for _, r := range del.DeletedRelations {
		if cerr := x.captureRelationDelete(ctx, r); cerr != nil {
			res.Notes = append(res.Notes, cerr.Error())
		}
	}
}

// ---- drop_relations ----

type dropRelationsStep struct {
	Type string `yaml:"type"`
}

func (s *dropRelationsStep) Kind() string   { return "drop_relations" }
func (s *dropRelationsStep) Target() string { return s.Type }

func (s *dropRelationsStep) Validate(_, to metamodel.ShapeProjection) error {
	if s.Type == "" {
		return errors.New("type is required")
	}
	if _, ok := to.Relations[s.Type]; ok {
		return fmt.Errorf("relation type %q still exists in the to-schema — only types unknown to the new schema may be dropped", s.Type)
	}
	return nil
}

func (s *dropRelationsStep) Run(ctx context.Context, x *Exec) (StepResult, error) {
	res := StepResult{Kind: s.Kind(), Target: s.Target()}
	rels, err := collectRelations(ctx, x.Store, s.Type)
	if err != nil {
		return res, err
	}
	res.Affected = len(rels)
	if !x.Apply {
		return res, nil
	}
	for _, r := range rels {
		if capErr := x.captureRelationDelete(ctx, r); capErr != nil {
			return res, capErr
		}
		delErr := x.Store.DeleteRelation(ctx, r.Identity())
		if delErr != nil && !errors.Is(delErr, store.ErrNotFound) {
			return res, delErr
		}
	}
	return res, nil
}

// isEmptyValue reports whether a stored property value counts as "missing"
// for set_default's only_missing semantics.
func isEmptyValue(v any) bool {
	switch val := v.(type) {
	case nil:
		return true
	case string:
		return val == ""
	case []any:
		return len(val) == 0
	}
	return false
}

// ---- shared collection helpers ----

// collectEntityFaces returns every id of type typ, in listing order, and each
// id's rows at every face. A dropped type goes as a whole entity, so a faced
// type's rows, which have no zero face (DEC-NPZICR), are dropped with it.
func collectEntityFaces(
	ctx context.Context, st store.Store, typ string,
) (ids []string, faces map[string][]*entity.Entity, err error) {
	faces = map[string][]*entity.Entity{}
	for e, err := range st.ListEntities(ctx, store.EntityQuery{Type: typ, Faces: store.AllFaces()}) {
		if err != nil {
			return nil, nil, err
		}
		if _, seen := faces[e.ID]; !seen {
			ids = append(ids, e.ID)
		}
		faces[e.ID] = append(faces[e.ID], e)
	}
	return ids, faces, nil
}

func collectRelations(ctx context.Context, st store.Store, typ string) ([]*entity.Relation, error) {
	var rels []*entity.Relation
	for r, err := range st.ListRelations(ctx, store.RelationQuery{Type: typ}) {
		if err != nil {
			return nil, err
		}
		rels = append(rels, r)
	}
	return rels, nil
}
