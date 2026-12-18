package httpapi

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/Sourcehaven-BV/rela/internal/acl"
	"github.com/Sourcehaven-BV/rela/internal/dataentryconfig"
	entityPkg "github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/metamodel"
	"github.com/Sourcehaven-BV/rela/internal/store"
	"github.com/Sourcehaven-BV/rela/internal/visibility"
	v1 "github.com/Sourcehaven-BV/rela/pkg/apiwire/v1"
)

// The request parameters that narrow a collection read to one tab of an
// entity page (`pages.<p>.entity_type`), for the anchor entity the page shows.
//
// Like [listIDParam], the parameters carry ids, never an expression. The
// relation and direction come from the tab's `scope:` in config, so a caller
// can only choose among narrowings the operator declared. And a narrowing
// only ever removes rows: the scope is an intersection with the ACL-scoped
// set, never a second source of rows.
const (
	scopePageParam   = "scope_page"
	scopeTabParam    = "scope_tab"
	scopeAnchorParam = "anchor"
)

// errPageAnchorNotFound reports an anchor the principal cannot read, or that
// does not exist, or that is not of the page's entity type. The three are one
// error on purpose: they answer with the same 404 an entity GET gives, so the
// parameter is not an existence oracle.
var errPageAnchorNotFound = errors.New("page anchor not found")

// hasPageScope reports whether the request names a page scope at all. The
// list pushdown declines on this before resolution, since a scoped request
// narrows the population the store would otherwise page and count.
func hasPageScope(query map[string][]string) bool {
	return len(query[anchorParam]) > 0 || len(query[contextParam]) > 0 ||
		len(query[scopePageParam]) > 0 || len(query[scopeTabParam]) > 0 || len(query[scopeAnchorParam]) > 0
}

// hasTabScope reports whether the request names a page tab scope.
func hasTabScope(query map[string][]string) bool {
	return len(query[scopePageParam]) > 0 || len(query[scopeTabParam]) > 0 || len(query[scopeAnchorParam]) > 0
}

// resolvePageScope returns the ids of the rows a page tab keeps for its
// anchor: the entities the anchor reaches over the tab's scope relation.
// active is false when the request names no page scope. ordering is non-nil
// when rows show in relation order. Errors: a bad page, tab or type is
// errBadFilter; an anchor the principal cannot see is errPageAnchorNotFound
// (the uniform 404); gate and store failures wrap errACLListQuery and
// errListLoad. Cost: one gated anchor read and ONE relation query, plus
// batched gates independent of the number of rows.
func resolvePageScope(
	ctx context.Context, a *App, query map[string][]string, typeName string,
) (ids map[string]bool, ordering *relationOrdering, active bool, err error) {
	if !hasPageScope(query) {
		return nil, nil, false, nil
	}
	if len(query[queryIDParam]) > 0 && (len(query[anchorParam]) > 0 || len(query[contextParam]) > 0) {
		if hasTabScope(query) {
			return nil, nil, false, fmt.Errorf("%w: a query read narrows by via or by a page tab, not both", errBadFilter)
		}
		return resolveQueryAnchor(ctx, a, query, typeName)
	}
	pageID, tabID, anchor, err := pageScopeParams(query)
	if err != nil {
		return nil, nil, false, err
	}
	state := a.State()
	page, ok := state.Cfg.Pages[pageID]
	if !ok || !page.IsEntityPage() {
		return nil, nil, false, fmt.Errorf("%w: %s %q is not an entity page", errBadFilter, scopePageParam, pageID)
	}
	tab, ok := page.Tab(tabID)
	if !ok || tab.Scope == nil || tab.Scope.Root {
		return nil, nil, false, fmt.Errorf("%w: page %q has no tab %q scoped by a relation",
			errBadFilter, pageID, tabID)
	}
	if rowType := pageTabRowType(state.Cfg, tab); rowType != typeName {
		return nil, nil, false, fmt.Errorf("%w: tab %q of page %q shows %q, not %q",
			errBadFilter, tabID, pageID, rowType, typeName)
	}

	e, err := readPageAnchor(ctx, a, page.EntityType, anchor)
	if err != nil {
		return nil, nil, false, err
	}
	ids, ordering, err = anchorRows(ctx, a, state.Meta, query, e, *tab.Scope, typeName)
	return ids, ordering, err == nil, err
}

// anchorRows returns the ids [anchorReach] gives and, when the request names
// no sort and the relation is orderable on the anchor's side, their order.
func anchorRows(
	ctx context.Context, a *App, meta *metamodel.Metamodel, query map[string][]string,
	e *entityPkg.Entity, sc dataentryconfig.PageTabScope, rowType string,
) (map[string]bool, *relationOrdering, error) {
	rels, ids, err := anchorReach(ctx, a, meta, e, sc, rowType)
	if err != nil {
		return nil, nil, err
	}
	if sc.IsWalk() {
		return ids, nil, nil
	}
	incoming := sc.ResolvedDirection(e.Type, meta).IsIncoming()
	if len(parseSortParam(query)) > 0 || orderPropertyOf(meta, sc.Relation, incoming) == "" {
		return ids, nil, nil
	}
	ordering, err := newRelationOrdering(ctx, a.affordances, meta, e, sc.Relation, incoming, rels)
	if err != nil {
		return nil, nil, fmt.Errorf("%w: %w", errACLListQuery, err)
	}
	return ids, ordering, nil
}

// readPageAnchor reads the anchor of an entity page tab or an entity
// dashboard. It goes through the same gated read an entity GET does, so a
// hidden anchor, a missing one and one of another type are all
// errPageAnchorNotFound, the uniform 404.
func readPageAnchor(ctx context.Context, a *App, anchorType, anchor string) (*entityPkg.Entity, error) {
	e, visible, err := a.visibleReader.address(ctx, anchorType, anchor)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", errACLListQuery, err)
	}
	if !visible || e.Type != anchorType {
		return nil, errPageAnchorNotFound
	}
	return e, nil
}

// anchorReach returns the edges of the scope's relation at the anchor and the
// ids at their other end. An `along:` scope returns no edges and the ids of
// [anchorWalk]; rowType is the type of the rows it keeps. An outgoing scope keeps only edges the anchor's
// face owns; an incoming scope keeps only edges whose source the reader may
// read at the tail face, so a row is never reached through an unreadable
// face. The ids are a narrowing to intersect with gated rows. Cost: ONE
// relation query plus one batched endpoint gate.
func anchorReach(
	ctx context.Context, a *App, meta *metamodel.Metamodel, e *entityPkg.Entity, sc dataentryconfig.PageTabScope,
	rowType string,
) ([]*entityPkg.Relation, map[string]bool, error) {
	if sc.IsWalk() {
		ids, err := anchorWalk(ctx, a, meta, e, sc, rowType)
		return nil, ids, err
	}
	dir := sc.ResolvedDirection(e.Type, meta)
	q := store.RelationQuery{EntityIDs: []string{e.ID}, Type: sc.Relation, Direction: relationDirection(dir)}
	var rels []*entityPkg.Relation
	for r, lerr := range a.store.ListRelations(ctx, q) {
		if lerr != nil {
			return nil, nil, fmt.Errorf("%w: page scope: %w", errListLoad, lerr)
		}
		rels = append(rels, r)
	}
	if dir.IsIncoming() {
		var err error
		if rels, err = a.visibleReader.readableRelations(ctx, rels); err != nil {
			return nil, nil, fmt.Errorf("%w: page scope: %w", errACLListQuery, err)
		}
	} else {
		rels = edgesOwnedBy(meta, rels, e.Face)
	}
	ids := make(map[string]bool, len(rels))
	for _, r := range rels {
		if dir.IsIncoming() {
			ids[r.From] = true
		} else {
			ids[r.To] = true
		}
	}
	return rels, ids, nil
}

// pageWalkRowCap caps the gated rows one page scope walk may hold. A test
// lowers it to reach the cap with a small graph.
var pageWalkRowCap = store.AlongRowCap

// anchorWalk returns the ids of the rows an `along:` scope reaches from the
// anchor (TKT-EEPNKCM): every entity of the tab's row type the walk visits
// at a segment it may end on, each hop gated by the request's read gate in
// its world ([visibility.Rollups.Reach]). A walk over its cap is
// errReadTooLarge, never a truncated list. Cost: ONE store call, one
// statement on postgres and SQLite, whatever the number of rows.
func anchorWalk(
	ctx context.Context, a *App, meta *metamodel.Metamodel, e *entityPkg.Entity, sc dataentryconfig.PageTabScope,
	rowType string,
) (map[string]bool, error) {
	if worldFromContext(ctx).blocksAllReads() {
		return map[string]bool{}, nil
	}
	steps, depth, problems := dataentryconfig.ResolveWalk(sc, e.Type, meta)
	if len(problems) > 0 {
		return nil, fmt.Errorf("%w: page scope: %s", errListLoad, strings.Join(problems, "; "))
	}
	gate := visibility.ReadQueryFunc(func(ctx context.Context, t string) (acl.ReadQueryResult, error) {
		return readGateFromContext(ctx).ReadQuery(ctx, t), nil
	})
	r, err := visibility.NewRollups(nil, a.store, gate, a.fieldResolver)
	if err != nil {
		return nil, fmt.Errorf("%w: page scope: %w", errListLoad, err)
	}
	ids, over, err := r.WithRowCap(pageWalkRowCap).Reach(
		ctx, steps, depth, e.ID, rowType, worldScopeFrom(ctx))
	switch {
	case err != nil:
		return nil, fmt.Errorf("%w: page scope: %w", errACLListQuery, err)
	case over:
		return nil, fmt.Errorf("%w: the page scope walk reaches more than %d rows or %d edges in one hop",
			errReadTooLarge, pageWalkRowCap, store.AlongHopCap)
	}
	out := make(map[string]bool, len(ids))
	for _, id := range ids {
		out[id] = true
	}
	return out, nil
}

// pageScopeParams reads the three parameters. All three are required once
// any is given, and none may repeat: a half-named scope would otherwise read
// as no scope and widen the list to the whole type.
func pageScopeParams(query map[string][]string) (page, tab, anchor string, err error) {
	values := make([]string, 0, 3)
	for _, key := range []string{scopePageParam, scopeTabParam, scopeAnchorParam} {
		v := query[key]
		if len(v) != 1 || v[0] == "" {
			return "", "", "", fmt.Errorf("%w: %s, %s and %s must each be given exactly once",
				errBadFilter, scopePageParam, scopeTabParam, scopeAnchorParam)
		}
		values = append(values, v[0])
	}
	return values[0], values[1], values[2], nil
}

// pageTabLinks returns the relations a row created on a tab of an entity
// page is linked to the anchor over, one per type the tab can show. A list or
// kanban tab gives its scope relation for its row type. A `scope: root` gantt
// tab gives each hierarchy relation that starts at the anchor type, for each
// child type the gantt draws. Other tabs give none.
//
// The SPA links a row created from the space's Create menu with these, so the
// row appears on the page it was created from. They are a convenience, not a
// gate: the link is an ordinary relation write under the normal ACL.
func pageTabLinks(
	cfg *dataentryconfig.Config, meta *metamodel.Metamodel, anchorType string, tab dataentryconfig.PageTab,
) []v1.SidebarPageLink {
	switch sc := tab.Scope; {
	case sc == nil:
		return nil
	case sc.Root:
		return ganttRootLinks(cfg, meta, anchorType, tab.Gantt)
	case sc.IsWalk():
		return walkLinks(meta, anchorType, pageTabRowType(cfg, tab), *sc)
	default:
		rowType := pageTabRowType(cfg, tab)
		if rowType == "" {
			return nil
		}
		return []v1.SidebarPageLink{{
			Type: rowType, Relation: sc.Relation, Direction: string(sc.ResolvedDirection(anchorType, meta)),
		}}
	}
}

// walkLinks returns the link of an `along:` tab: its first step, when a row
// linked to the anchor over that step alone is one the tab shows. That holds
// when the first step reaches the row type and the walk may end after it.
// Otherwise a new row would need an entity between it and the anchor, and
// the tab offers no link.
func walkLinks(
	meta *metamodel.Metamodel, anchorType, rowType string, sc dataentryconfig.PageTabScope,
) []v1.SidebarPageLink {
	if meta == nil || rowType == "" {
		return nil
	}
	steps, _, problems := dataentryconfig.ResolveWalk(sc, anchorType, meta)
	if len(problems) > 0 || len(steps) == 0 || !slices.Contains(steps[0].Reaches, rowType) {
		return nil
	}
	if !slices.Contains(metamodel.AlongStepEnds(steps), 0) {
		return nil
	}
	dir := dataentryconfig.DirectionOutgoing
	if steps[0].SourceIsTo {
		dir = dataentryconfig.DirectionIncoming
	}
	return []v1.SidebarPageLink{{Type: rowType, Relation: steps[0].Relation, Direction: string(dir)}}
}

// ganttRootLinks returns the links of a gantt tab rooted at the anchor: each
// hierarchy relation that starts at the anchor type, for each child type the
// gantt draws. Hierarchy edges run parent to child, so the link is outgoing.
func ganttRootLinks(
	cfg *dataentryconfig.Config, meta *metamodel.Metamodel, anchorType, gantt string,
) []v1.SidebarPageLink {
	g, ok := cfg.Gantts[gantt]
	if !ok || meta == nil {
		return nil
	}
	var out []v1.SidebarPageLink
	for _, rel := range g.Hierarchy {
		def, ok := meta.GetRelationDef(rel)
		if !ok || !slices.Contains(def.From, anchorType) {
			continue
		}
		for _, child := range def.To {
			if _, drawn := g.Sources[child]; drawn {
				out = append(out, v1.SidebarPageLink{
					Type: child, Relation: rel, Direction: string(dataentryconfig.DirectionOutgoing),
				})
			}
		}
	}
	return out
}

// pageTabRowType is the entity type a list or kanban tab shows, or "".
func pageTabRowType(cfg *dataentryconfig.Config, tab dataentryconfig.PageTab) string {
	switch {
	case tab.List != "":
		return cfg.Lists[tab.List].EntityType
	case tab.Kanban != "":
		return cfg.Kanbans[tab.Kanban].EntityType
	default:
		return ""
	}
}

// resolveQueryAnchor is [resolvePageScope] for a named query read that
// narrows by one of the query's anchors (via=<i>&context=<id>). The
// anchor's direction is the row's, so the scope from the context is the
// opposite one. The context goes through the same gated read as a page
// anchor: a hidden, missing or wrongly typed context is the uniform 404.
func resolveQueryAnchor(
	ctx context.Context, a *App, query map[string][]string, typeName string,
) (ids map[string]bool, order *relationOrdering, scoped bool, err error) {
	state := a.State()
	q, ok := state.Cfg.Queries[queryGet(query, queryIDParam)]
	if !ok || q.IsMultiType() || q.EntityType != typeName {
		return nil, nil, false, fmt.Errorf("%w: unknown query", errBadFilter)
	}
	e, scope, err := queryContext(ctx, a, state.Meta, q, query)
	if err != nil {
		return nil, nil, false, err
	}
	ids, order, err = anchorRows(ctx, a, state.Meta, query, e, scope, typeName)
	return ids, order, err == nil, err
}

// queryReach returns the ids of the rows related to the context a read of q
// names, or nil when it names none. The ids can be hidden from the reader:
// they only narrow a gated read.
func queryReach(
	ctx context.Context, a *App, meta *metamodel.Metamodel, q dataentryconfig.Query, query map[string][]string,
) (map[string]bool, error) {
	if len(query[anchorParam]) == 0 && len(query[contextParam]) == 0 {
		return nil, nil //nolint:nilnil // nil is the documented "not narrowed"
	}
	e, scope, err := queryContext(ctx, a, meta, q, query)
	if err != nil {
		return nil, err
	}
	_, ids, err := anchorReach(ctx, a, meta, e, scope, q.EntityType)
	return ids, err
}

// queryContext reads the context entity of a read of q through the gated read
// of a page anchor. It also returns the relation of the anchor `via` names, in
// the direction from the context to the rows.
func queryContext(
	ctx context.Context, a *App, meta *metamodel.Metamodel, q dataentryconfig.Query, query map[string][]string,
) (*entityPkg.Entity, dataentryconfig.PageTabScope, error) {
	none := dataentryconfig.PageTabScope{}
	an, err := queryAnchorOf(q, query)
	if err != nil || an == nil {
		return nil, none, fmt.Errorf("%w: %w", errBadFilter, err)
	}
	return relatedItem(ctx, a, meta, *an, query[contextParam][0])
}

// relatedItem reads item id on the far side of anchor an through the
// gated read of a page anchor, and returns the relation in the direction from
// the item to the rows. A hidden, missing, malformed or wrongly typed id is
// errPageAnchorNotFound. Config load settles the direction of every anchor
// and param, so a read never guesses the side; an empty one is errBadFilter.
func relatedItem(
	ctx context.Context, a *App, meta *metamodel.Metamodel, an dataentryconfig.QueryAnchor, id string,
) (*entityPkg.Entity, dataentryconfig.PageTabScope, error) {
	none := dataentryconfig.PageTabScope{}
	def, ok := meta.GetRelationDef(an.Relation)
	if !ok {
		return nil, none, fmt.Errorf("%w: unknown relation %q", errBadFilter, an.Relation)
	}
	rowDir := an.Direction
	if rowDir == "" {
		return nil, none, fmt.Errorf("%w: relation %q of the query has no direction", errBadFilter, an.Relation)
	}
	scope := dataentryconfig.PageTabScope{Relation: an.Relation, Direction: dataentryconfig.DirectionOutgoing}
	ends := def.From
	if !rowDir.IsIncoming() {
		scope.Direction, ends = dataentryconfig.DirectionIncoming, def.To
	}
	for _, t := range ends {
		e, err := readPageAnchor(ctx, a, t, id)
		if err == nil {
			return e, scope, nil
		}
		if !errors.Is(err, errPageAnchorNotFound) {
			return nil, none, err
		}
	}
	return nil, none, errPageAnchorNotFound
}

// queryParamReach returns the ids of the rows the relation params of a read
// of q keep: per param the rows linked to any of its items, and of several
// params the rows in all of them. It returns nil when no relation param names
// an id. A param with ids always gives a set, so ids that all miss give an
// empty set, which keeps no rows. A hidden, missing, malformed or wrongly
// typed item adds no rows and no error, so the answer is the same as for an
// item without links. The ids can be hidden from the reader: they only narrow
// a gated read.
func queryParamReach(
	ctx context.Context, a *App, meta *metamodel.Metamodel, q dataentryconfig.Query, query map[string][]string,
) (map[string]bool, error) {
	byParam, err := relationParamIDs(q, query)
	if err != nil {
		return nil, err
	}
	var reach map[string]bool
	for _, name := range slices.Sorted(maps.Keys(byParam)) {
		an := q.Params[name].Anchor()
		rows := map[string]bool{}
		for _, id := range byParam[name] {
			e, scope, err := relatedItem(ctx, a, meta, an, id)
			if errors.Is(err, errPageAnchorNotFound) {
				continue
			}
			if err != nil {
				return nil, err
			}
			_, linked, err := anchorReach(ctx, a, meta, e, scope, q.EntityType)
			if err != nil {
				return nil, err
			}
			maps.Copy(rows, linked)
		}
		reach = intersectReach(reach, rows)
	}
	return reach, nil
}

// intersectReach is the rows in both id sets, where nil means "not
// narrowed". It is nil only when both are.
func intersectReach(a, b map[string]bool) map[string]bool {
	switch {
	case a == nil:
		return b
	case b == nil:
		return a
	}
	out := make(map[string]bool, min(len(a), len(b)))
	for id, ok := range a {
		if ok && b[id] {
			out[id] = true
		}
	}
	return out
}
