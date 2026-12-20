package entitymanager

import (
	"context"
	"fmt"
	"log/slog"
	"maps"
	"slices"

	"github.com/Sourcehaven-BV/rela/internal/audit"
	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/metamodel"
	"github.com/Sourcehaven-BV/rela/internal/store"
)

// assignManagedOrder fills in _order_out / _order_in on a new relation
// when the relation type is orderable and the caller has not supplied a
// finite numeric value. Auto-assignment uses AppendOrder over the
// existing siblings on the enabled side.
//
// A non-finite or non-numeric caller-supplied value is overwritten — the
// HTTP wire validators reject those at the boundary, but MCP/Lua/CLI
// write paths reach Manager directly and can submit garbage. We guarantee
// the on-disk relation always has a finite numeric value when the type
// declares the side orderable, regardless of write entry point.
//
// st is the store the siblings are read from: the Tx view when the caller
// runs the read and the create in one transaction.
func assignManagedOrder(
	ctx context.Context, st store.Store, meta *metamodel.Metamodel, rel *entity.Relation, relType string,
) error {
	relDef, ok := meta.Relations[relType]
	// Caller already validated the relation type via Validator.ValidateRelation. This
	// branch is only reachable through a metamodel reload race; failing loudly
	// surfaces the race rather than silently writing a relation with no managed
	// order.
	if !ok { // coverage-ignore-start: defensive: CreateRelation calls ValidateRelation(relType)
		// before assignManagedOrder, so an absent relType is only reachable via a
		// metamodel reload race between the two calls
		return fmt.Errorf("assignManagedOrder: relation type %q not found in metamodel", relType)
	} // coverage-ignore-end
	assignSide := func(prop string, query store.RelationQuery) error {
		if prop == "" {
			return nil
		}
		if rel.Properties == nil {
			rel.Properties = make(map[string]any)
		}
		if _, ok := FiniteOrder(rel.Properties[prop]); ok {
			return nil
		}
		vals, err := collectSiblingOrders(ctx, st, query, prop)
		if err != nil {
			return fmt.Errorf("collect siblings for %q: %w", prop, err)
		}
		rel.Properties[prop] = AppendOrder(vals)
		return nil
	}
	if err := assignSide(relDef.OutgoingOrderProperty(), store.RelationQuery{
		From: rel.From, Type: relType,
	}); err != nil {
		return err
	}
	return assignSide(relDef.IncomingOrderProperty(), store.RelationQuery{
		To: rel.To, Type: relType,
	})
}

// collectSiblingOrders walks relations matching q and returns the finite
// float values present at prop.
func collectSiblingOrders(ctx context.Context, st store.Store, q store.RelationQuery, prop string) ([]float64, error) {
	var vals []float64
	for r, err := range st.ListRelations(ctx, q) {
		if err != nil {
			return nil, err
		}
		if v, ok := FiniteOrder(r.Properties[prop]); ok {
			vals = append(vals, v)
		}
	}
	return vals, nil
}

// touchesOrderKey reports whether opts modifies the given property key,
// either by setting a new value or by unsetting it.
func touchesOrderKey(opts entity.RelationOptions, key string) bool {
	if _, ok := opts.Properties[key]; ok {
		return true
	}
	return slices.Contains(opts.MetaUnset, key)
}

// validateOrderUpdate rejects non-finite numeric values on managed order
// properties at the Manager layer so MCP/Lua/CLI write paths can't bypass
// the wire validators. Wire validation runs before Manager for HTTP; this
// is the engine-level backstop.
func validateOrderUpdate(opts entity.RelationOptions, relDef metamodel.RelationDef) error {
	check := func(prop string) error {
		v, present := opts.Properties[prop]
		if !present {
			return nil
		}
		if _, ok := FiniteOrder(v); !ok {
			return fmt.Errorf("invalid value for %s: must be a finite number, got %T", prop, v)
		}
		return nil
	}
	if p := relDef.OutgoingOrderProperty(); p != "" {
		if err := check(p); err != nil {
			return err
		}
	}
	if p := relDef.IncomingOrderProperty(); p != "" {
		if err := check(p); err != nil {
			return err
		}
	}
	return nil
}

// maybeRenumberSide rewrites the finite values at prop of the siblings q
// lists to dense ordinals 1..N when two are closer than
// OrderCollapseThreshold, and returns the rewritten edges to audit. A sibling
// without a finite value keeps none. Siblings are keyed by identity, so two
// tails of one triple are two (TKT-KQXVF7). st is the Tx view; the writes
// bypass UpdateRelation, which would start another renumber.
// judged is the verdict of [readableOrderSiblings]: a false edge is absent,
// and an edge it does not hold aborts the renumber, so an edge created after
// the check is never rewritten. Nil: accepted, meaning no restriction.
func maybeRenumberSide(
	ctx context.Context, st store.Store, q store.RelationQuery, prop string, judged map[entity.RelationKey]bool,
) ([]*entity.Relation, error) {
	var sibs []*entity.Relation
	for r, err := range st.ListRelations(ctx, q) {
		if err != nil {
			return nil, err
		}
		rewrite, known := judged[r.Identity()]
		if judged != nil && !known {
			slog.InfoContext(ctx, "renumber skipped: a sibling appeared after the order-key check",
				"relType", r.Type, "prop", prop)
			return nil, nil
		}
		if judged != nil && !rewrite {
			continue
		}
		c := *r
		if r.Properties != nil {
			c.Properties = make(map[string]any, len(r.Properties))
			maps.Copy(c.Properties, r.Properties)
		}
		sibs = append(sibs, &c)
	}
	if len(sibs) < 2 {
		return nil, nil
	}

	values := make([]float64, 0, len(sibs))
	for _, r := range sibs {
		if v, ok := FiniteOrder(r.Properties[prop]); ok {
			values = append(values, v)
		}
	}
	slices.Sort(values)
	if !NeedsRenumber(values) {
		return nil, nil
	}

	type planEntry struct {
		rel    *entity.Relation
		newVal float64
	}
	withValue := make([]*entity.Relation, 0, len(sibs))
	for _, r := range sibs {
		if _, ok := FiniteOrder(r.Properties[prop]); ok {
			withValue = append(withValue, r)
		}
	}
	asValues := make([]entity.Relation, len(withValue))
	for i, r := range withValue {
		asValues[i] = *r
	}
	sorted := SortRelations(asValues, prop)
	byKey := make(map[entity.RelationKey]*entity.Relation, len(withValue))
	for _, r := range withValue {
		byKey[r.Identity()] = r
	}
	plan := make([]planEntry, 0, len(sorted))
	for i, s := range sorted {
		newVal := float64(i + 1)
		r := byKey[s.Identity()]
		if cur, ok := FiniteOrder(r.Properties[prop]); ok && cur == newVal {
			continue
		}
		plan = append(plan, planEntry{rel: r, newVal: newVal})
	}

	updated := make([]*entity.Relation, 0, len(plan))
	for _, p := range plan {
		props := make(map[string]any, len(p.rel.Properties)+1)
		maps.Copy(props, p.rel.Properties)
		props[prop] = p.newVal
		data := store.RelationData{Properties: props, Content: p.rel.Content}
		u, err := st.UpdateRelation(ctx, p.rel.Identity(), data)
		if err != nil {
			return nil, fmt.Errorf("renumber write failed for %s: %w", p.rel.Key(), err)
		}
		updated = append(updated, u)
	}
	return updated, nil
}

// renumberPlan holds, per order side, the verdict of [readableOrderSiblings]
// for the renumber after an explicit order write. A nil side runs none.
type renumberPlan struct {
	out, in map[entity.RelationKey]bool
}

// planRenumber judges, before an explicit order write of the edge at key, the
// renumber that would follow it on each touched side. It runs the checks of
// a move (BUG-T0MFVJG): siblings the caller cannot read count as absent, and
// when the written value collapses a gap among the rest, each one's source
// must allow the update and the order key, on every handle. A refusal
// refuses the write. This plan is the only decision; a handler check is early.
func planRenumber(
	ctx context.Context, m *Manager, key entity.RelationKey, relDef metamodel.RelationDef,
	opts entity.RelationOptions, touchedOut, touchedIn bool,
) (renumberPlan, error) {
	var plan renumberPlan
	var err error
	if touchedOut {
		if plan.out, err = judgeRenumberSide(ctx, m, key, relDef.OutgoingOrderProperty(), false, opts); err != nil {
			return renumberPlan{}, err
		}
	}
	if touchedIn {
		if plan.in, err = judgeRenumberSide(ctx, m, key, relDef.IncomingOrderProperty(), true, opts); err != nil {
			return renumberPlan{}, err
		}
	}
	return plan, nil
}

// judgeRenumberSide is [planRenumber] for one side. It returns nil when the
// write leaves no gap to renumber among the siblings the caller can read.
func judgeRenumberSide(
	ctx context.Context, m *Manager, key entity.RelationKey, prop string, incoming bool, opts entity.RelationOptions,
) (map[entity.RelationKey]bool, error) {
	value := opts.Properties[prop]
	if slices.Contains(opts.MetaUnset, prop) {
		value = nil
	}
	follows := func(readable []*entity.Relation) bool { return RenumberFollows(readable, key, prop, value) }
	judged, rewrites, err := readableOrderSiblings(ctx, m, key, entity.OrderPosition{Incoming: incoming}, follows)
	if err != nil || !rewrites {
		return nil, err
	}
	if err := checkOrderKeyMeta(ctx, m, key, judged, prop); err != nil {
		return nil, err
	}
	return judged, nil
}

// runRenumberAfterUpdate runs the renumber [planRenumber] judged, after the
// update succeeded. Each side runs in its own [store.Transactor.Tx], so a
// renumber failure is logged and does not undo the update. Each rewrite is
// audited in that Tx with a renumber triggered-by marker (issue #886).
func (m *Manager) runRenumberAfterUpdate(ctx context.Context, key entity.RelationKey, plan renumberPlan) {
	relDef, ok := m.deps.Meta.Relations[key.Type]
	if !ok {
		return
	}
	renumber := func(incoming bool, prop string, judged map[entity.RelationKey]bool) {
		if judged == nil {
			return
		}
		err := auditTx(ctx, m.deps, true, func(txCtx context.Context, view store.Store) error {
			updated, rErr := maybeRenumberSide(txCtx, view, orderSiblingQuery(key, incoming), prop, judged)
			if rErr != nil {
				return rErr
			}
			return auditRenumbered(txCtx, m, view, prop, updated)
		})
		if err != nil {
			slog.ErrorContext(ctx, "renumber failed", "relation", key.String(), "incoming", incoming, "err", err)
		}
	}
	renumber(false, relDef.OutgoingOrderProperty(), plan.out)
	renumber(true, relDef.IncomingOrderProperty(), plan.in)
}

// moveRelation is [Manager.UpdateRelation] for a [entity.RelationOptions]
// with a Position, after its authorization. The sibling read, the
// placement and every write share one [store.Store.Tx], so a concurrent
// move or renumber cannot slip between the values read and the values
// written. The audit records are written in it too: one per sibling the
// densify rewrote, marked as a renumber, and one for the moved edge.
//
// A package function rather than a Manager method: the Manager is at its
// plimsoll method line.
func moveRelation(
	ctx context.Context, m *Manager, key entity.RelationKey, relDef metamodel.RelationDef, hasDef bool,
	opts entity.RelationOptions,
) (*entity.Relation, error) {
	if len(opts.Properties) > 0 || len(opts.MetaUnset) > 0 || opts.Content != nil {
		return nil, fmt.Errorf("%w: a position cannot be combined with property or content changes",
			ErrInvalidOrderPosition)
	}
	prop := relDef.OutgoingOrderProperty()
	if opts.Position.Incoming {
		prop = relDef.IncomingOrderProperty()
	}
	if !hasDef || prop == "" {
		return nil, fmt.Errorf("%w: %s", ErrRelationNotOrderable, key.Type)
	}
	readable, _, rErr := readableOrderSiblings(ctx, m, key, *opts.Position, alwaysWrites)
	if rErr != nil {
		return nil, rErr
	}
	if gErr := checkRelationMoveMeta(ctx, m, key, readable, prop); gErr != nil {
		return nil, gErr
	}
	keep := func(r *entity.Relation) bool { return readable[r.Identity()] }
	var moved *entity.Relation
	var densified []*entity.Relation
	err := auditTx(ctx, m.deps, true, func(txCtx context.Context, view store.Store) error {
		if _, gErr := view.GetRelation(txCtx, key); gErr != nil {
			return fmt.Errorf("%w: %s", ErrRelationNotFound, key)
		}
		siblings, lErr := listOrderSiblings(txCtx, view, key, opts.Position.Incoming, keep)
		if lErr != nil {
			return lErr
		}
		plan, pErr := PlaceOrder(siblings, key, *opts.Position, prop)
		if pErr != nil {
			return pErr
		}
		var wErr error
		if moved, densified, wErr = writeOrderPlan(txCtx, view, siblings, plan, key, prop); wErr != nil {
			return wErr
		}
		var aErr error
		moved, aErr = auditMove(txCtx, m, view, key, prop, moved, densified)
		return aErr
	})
	if err != nil {
		return nil, err
	}
	return moved, nil
}

// listOrderSiblings reads the siblings of key that a move reorders, on
// view, keeping those keep accepts.
func listOrderSiblings(
	ctx context.Context, view store.Store, key entity.RelationKey, incoming bool, keep func(*entity.Relation) bool,
) ([]entity.Relation, error) {
	var siblings []entity.Relation
	for r, err := range view.ListRelations(ctx, orderSiblingQuery(key, incoming)) {
		if err != nil {
			return nil, err
		}
		if keep(r) {
			siblings = append(siblings, *r)
		}
	}
	return siblings, nil
}

// auditMove writes the records of a move on view: one per densified
// sibling, then one for the moved edge. It returns the moved edge, read
// back when the move kept its value. A densify can keep the moved edge's
// value and renumber the siblings around it; a no-op move rewrites nothing
// at all and records nothing.
func auditMove(
	ctx context.Context, m *Manager, view store.Store, key entity.RelationKey, prop string,
	moved *entity.Relation, densified []*entity.Relation,
) (*entity.Relation, error) {
	if err := auditRenumbered(ctx, m, view, prop, densified); err != nil {
		return nil, err
	}
	if moved == nil {
		got, err := view.GetRelation(ctx, key)
		if err != nil {
			return nil, err
		}
		if len(densified) == 0 {
			return got, nil
		}
		moved = got
	}
	return moved, m.recordRelationAudit(ctx, view, audit.OpUpdateRelation, moved, "moved "+prop)
}

// auditRenumbered writes a renumber record on view for each sibling a
// renumber or densify rewrote.
func auditRenumbered(ctx context.Context, m *Manager, view store.Store, prop string, updated []*entity.Relation) error {
	renumberCtx := audit.WithTriggeredBy(ctx, "renumber:"+prop)
	for _, u := range updated {
		if err := m.recordRelationAudit(renumberCtx, view, audit.OpUpdateRelation, u, "renumbered "+prop); err != nil {
			return err
		}
	}
	return nil
}

// orderSiblingQuery lists the edges on key's order side: the source's
// edges of the type on the outgoing side, every edge into the target on
// the incoming side.
func orderSiblingQuery(key entity.RelationKey, incoming bool) store.RelationQuery {
	if incoming {
		return store.RelationQuery{To: key.To, Type: key.Type}
	}
	return store.RelationQuery{From: key.From, Type: key.Type}
}

// orderSiblingFilter keeps the siblings a move plans among: the edges in
// pos.Among, and the moved edge itself. An edge the caller cannot see must
// not shape the result. On the outgoing side it keeps only the moved
// edge's own tail, which is the list a reader sees and the one tail the
// update was authorized for. The target side has no face, so an incoming
// list spans every tail.
func orderSiblingFilter(key entity.RelationKey, pos entity.OrderPosition) func(*entity.Relation) bool {
	var among map[entity.RelationKey]bool
	if pos.Among != nil {
		among = make(map[entity.RelationKey]bool, len(pos.Among))
		for _, k := range pos.Among {
			among[k] = true
		}
	}
	return func(r *entity.Relation) bool {
		if !pos.Incoming && r.FromFace != key.FromFace {
			return false
		}
		return among == nil || among[r.Identity()] || r.Identity() == key
	}
}

// readableOrderSiblings judges the edges on key's order side for a reorder.
// The map holds every listed edge: true for key and for each sibling
// [orderSiblingFilter] keeps whose other endpoint the caller can read, false
// for the rest, which the reorder treats as absent. rewrites is false when
// writes, given the readable siblings, reports that none is rewritten. On the
// incoming side it then authorizes an update of each readable sibling's
// source, since an edge belongs to its source; one denial refuses the write.
// A missing source has an empty type, which matches no grant. It runs before
// the write's transaction, which rewrites only true edges.
func readableOrderSiblings(
	ctx context.Context, m *Manager, key entity.RelationKey, pos entity.OrderPosition,
	writes func(readable []*entity.Relation) bool,
) (judged map[entity.RelationKey]bool, rewrites bool, err error) {
	keep := orderSiblingFilter(key, pos)
	judged = map[entity.RelationKey]bool{key: true}
	var siblings []*entity.Relation
	var ids []string
	seenID := map[string]bool{}
	for r, err := range m.deps.Store.ListRelations(ctx, orderSiblingQuery(key, pos.Incoming)) {
		if err != nil {
			return nil, false, err
		}
		if r.Identity() == key {
			continue
		}
		judged[r.Identity()] = false
		if !keep(r) {
			continue
		}
		siblings = append(siblings, r)
		if id := siblingEndpoint(r, pos.Incoming); !seenID[id] {
			seenID[id] = true
			ids = append(ids, id)
		}
	}
	eps, err := newEndpointGate(ctx, m, ids, pos.Incoming)
	if err != nil {
		return nil, false, err
	}
	readable := make([]*entity.Relation, 0, len(siblings))
	for _, r := range siblings {
		ok, err := eps.endpointVisible(ctx, siblingEndpoint(r, pos.Incoming), siblingFace(r, pos.Incoming))
		if err != nil {
			return nil, false, err
		}
		if ok {
			readable = append(readable, r)
		}
	}
	if !writes(readable) {
		return judged, false, nil
	}
	for _, r := range readable {
		if pos.Incoming {
			if aErr := m.authorizeAndAudit(ctx,
				RelationUpdateRequest(m.deps.Meta, key.Type, eps.family(r.From).typ, r.From, r.FromFace)); aErr != nil {
				return nil, false, aErr
			}
		}
		judged[r.Identity()] = true
	}
	return judged, true, nil
}

// alwaysWrites is the writes argument of [readableOrderSiblings] for a move,
// which may rewrite any sibling.
func alwaysWrites([]*entity.Relation) bool { return true }

// siblingFace is the tail the endpoint gate reads r's other endpoint at: the
// source's tail on the incoming side; a target has no tail.
func siblingFace(r *entity.Relation, incoming bool) entity.Face {
	if incoming {
		return r.FromFace
	}
	return entity.ImplicitFace
}

// siblingEndpoint is the id of r's endpoint that is not shared by every
// edge on the order side: the source on the incoming side, the target on
// the outgoing one.
func siblingEndpoint(r *entity.Relation, incoming bool) string {
	if incoming {
		return r.From
	}
	return r.To
}

// writeOrderPlan writes each planned order value to its sibling through
// view. It returns the moved edge, when the plan rewrote it, apart from the
// siblings a densify rewrote around it.
func writeOrderPlan(
	ctx context.Context, view store.Store, siblings []entity.Relation, plan map[entity.RelationKey]float64,
	key entity.RelationKey, prop string,
) (moved *entity.Relation, densified []*entity.Relation, err error) {
	for _, r := range siblings {
		value, ok := plan[r.Identity()]
		if !ok {
			continue
		}
		props := make(map[string]any, len(r.Properties)+1)
		maps.Copy(props, r.Properties)
		props[prop] = value
		u, wErr := view.UpdateRelation(ctx, r.Identity(), store.RelationData{Properties: props, Content: r.Content})
		if wErr != nil {
			return nil, nil, fmt.Errorf("move write failed: %w", wErr)
		}
		if r.Identity() == key {
			moved = u
		} else {
			densified = append(densified, u)
		}
	}
	return moved, densified, nil
}
