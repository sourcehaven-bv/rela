package httpapi

import (
	"fmt"
	"net/url"
	"strings"

	"github.com/Sourcehaven-BV/rela/internal/comments"
	"github.com/Sourcehaven-BV/rela/internal/metamodel"
	"github.com/Sourcehaven-BV/rela/internal/records"
)

// Route shapes are the live paths of the read routes a UI shows besides
// entities, lists and views: the sidebar's badges and generated entries,
// the caller's account, flows, dashboards and their cards, search, sankeys
// and documents. Each is replayed like the other shapes: as the subscriber,
// through the same handler and ACL middleware, and framed only when that
// principal's answer moved. So a change the subscriber cannot see never
// frames it, as long as the answer is a pure function of what the
// subscriber may read. All of them read the entity graph, so the rounds a
// graph write, a lease change or a reload starts cover them; data outside
// the graph (records, comments, piles, git) is not a route shape here.

// liveRoute describes one route shape: its query keys, the keys that may
// repeat, and whether it counts against the diagram caps.
type liveRoute struct {
	keys   map[string]bool
	repeat map[string]bool
	// heavy marks a replay that loads every row of its source types; such
	// subscriptions share the diagram caps with gantts. heavyWhen marks
	// one heavy by its query.
	heavy     bool
	heavyWhen func(url.Values) bool
	// filters accepts the list filter keys ([liveFilterKey]) beside keys.
	filters bool
}

var (
	liveRouteNoKeys = liveRoute{}
	liveRouteSpace  = liveRoute{keys: keySet("space")}
	liveRouteWorld  = liveRoute{keys: keySet("world")}
	// A job route learns its wake topic from its own replay (the job's
	// owner only); `after` pages its output.
	liveRouteJob = liveRoute{keys: keySet("after")}
	// The record routes read rows of one type; a write to the type wakes
	// them. An aggregate without an owner folds every owner, so it counts
	// against the diagram caps.
	liveRouteRecordList = liveRoute{keys: keySet("owner", "from", "to", "after", "limit")}
	liveRouteRecordAgg  = liveRoute{
		keys:      keySet("owner", "from", "to", "field", "bucket", "per_owner", "by"),
		repeat:    keySet("owner"),
		heavyWhen: func(q url.Values) bool { return len(q["owner"]) == 0 },
	}
	liveRouteRecordBatch = liveRoute{keys: keySet("owner", "from", "to"), repeat: keySet("owner")}
	liveRouteRecordTx    = liveRoute{keys: keySet("group")}
	// liveRouteNavStatus counts every badge list; a list the store cannot
	// count reads all its rows, so it counts against the diagram caps.
	liveRouteNavStatus = liveRoute{keys: keySet("space"), heavy: true}
	liveRouteFlowTasks = liveRoute{keys: keySet("flow", "page", "per_page")}
	liveRouteFlowRuns  = liveRoute{keys: keySet("flow", "status", "page", "per_page", "subject", "space")}
	// A dashboard folds every card, and a card may fold every row of a
	// type, so both count against the diagram caps.
	liveRouteDashboard = liveRoute{keys: keySet("name", "anchor", "world"), heavy: true}
	liveRouteCard      = liveRoute{keys: keySet("name", "card", "anchor", "world"), heavy: true}
	liveRouteSankey    = liveRoute{keys: keySet("world"), heavy: true}
	// liveRouteListRows is a list's rows by list id. q is refused for the
	// reason liveListKeys gives. A replay reads up to page*per_page rows of
	// every member type, so it counts against the diagram caps.
	liveRouteListRows = liveRoute{
		keys:    keySet("page", "per_page", "sort", "fields", "world", QueryScopeParam),
		filters: true, heavy: true,
	}
	// liveRouteDocument renders the whole document on each replay, so it
	// counts against the diagram caps too. refresh is refused: it would
	// bypass the document cache on every round.
	liveRouteDocument = liveRoute{keys: keySet("world", "return_to"), heavy: true}
	// liveRouteSearch is /_search. Unlike a list's q, search is safe live:
	// it runs inside the subscriber's read scope in the store
	// (visibility.SearchScoped), so a hidden row neither matches nor counts.
	// A search that counts by group reads every hit, so it counts against
	// the diagram caps.
	liveRouteSearch = liveRoute{
		keys:      keySet("q", "type", "limit", "page", "relation", "direction", "world", includeContentParam, groupByParam),
		heavyWhen: func(q url.Values) bool { return q.Get(groupByParam) != "" },
	}
)

// liveRouteOf parses the segments of a route shape. ok is false when segs
// name no route shape, so the caller tries the entity shapes.
func liveRouteOf(segs []string, meta *metamodel.Metamodel) (lp livePath, rt liveRoute, ok bool, err error) {
	route := func(r liveRoute) (livePath, liveRoute, bool, error) {
		return livePath{shape: liveRouteShape, route: segs}, r, true, nil
	}
	refuse := func(why string) (livePath, liveRoute, bool, error) {
		return livePath{}, liveRoute{}, true, fmt.Errorf("%w: %s", errLivePath, why)
	}
	n := len(segs)
	switch segs[0] {
	case navStatusRoute:
		if n == 1 {
			return route(liveRouteNavStatus)
		}
	case navItemsRoute:
		if n == 1 {
			return route(liveRouteSpace)
		}
	case "_me":
		if n == 1 {
			return route(liveRouteNoKeys)
		}
	case "_flows":
		switch {
		case n == 1:
			return route(liveRouteNoKeys)
		case n == 2 && segs[1] == "tasks":
			return route(liveRouteFlowTasks)
		case n == 2 && segs[1] == "runs":
			return route(liveRouteFlowRuns)
		case n == 3 && segs[1] == "runs" && isSafePathSegment(segs[2]) && !strings.HasPrefix(segs[2], "_"):
			return route(liveRouteNoKeys)
		}
		return refuse("invalid flow path")
	case dashboardRoute:
		switch {
		case n == 1:
			return route(liveRouteDashboard)
		case n == 2 && segs[1] == "card":
			return route(liveRouteCard)
		}
		return refuse("invalid dashboard path")
	case "_search":
		if n == 1 {
			return route(liveRouteSearch)
		}
	case "_lists":
		if n == 3 && isSafePathSegment(segs[1]) && segs[2] == "rows" {
			return route(liveRouteListRows)
		}
		return refuse("invalid list rows path")
	case "_sankeys":
		if n == 2 && isSafePathSegment(segs[1]) {
			return route(liveRouteSankey)
		}
		return refuse("invalid sankey name")
	case "_documents":
		return liveDocumentRoute(segs)
	case jobsSegment:
		if n == 2 && validJobID(segs[1]) {
			return route(liveRouteJob)
		}
		return refuse("invalid job id")
	case "_git", "_piles", "_records", "_comments":
		return liveDataRoute(segs, meta)
	default:
		return livePath{}, liveRoute{}, false, nil
	}
	return refuse("not a live route")
}

// liveDocumentRoute parses _documents/{name}[/{entity}]. The export is
// refused: it is a download, not a page.
func liveDocumentRoute(segs []string) (livePath, liveRoute, bool, error) {
	ok := len(segs) == 2 || len(segs) == 3 && checkLiveID(segs[2]) == nil
	if ok && isSafePathSegment(segs[1]) && segs[len(segs)-1] != exportSegment {
		return livePath{shape: liveRouteShape, route: segs}, liveRouteDocument, true, nil
	}
	return livePath{}, liveRoute{}, true, fmt.Errorf("%w: invalid document path", errLivePath)
}

// liveRouteQuery checks the query of a route shape against rt: every key
// accepted, and only a repeat key given more than once. Values are kept in
// their order, because a handler may read them in it.
func liveRouteQuery(query url.Values, rt liveRoute) (url.Values, error) {
	for k, vs := range query {
		if !rt.keys[k] && (!rt.filters || !liveFilterKey.MatchString(k)) {
			return nil, fmt.Errorf("%w: query parameter %q is not accepted", errLivePath, k)
		}
		if len(vs) != 1 && !rt.repeat[k] {
			return nil, fmt.Errorf("%w: query parameter %q is repeated", errLivePath, k)
		}
	}
	return query, nil
}

// routeString is the replay path of a route shape.
func (lp livePath) routeString() string {
	var b strings.Builder
	b.WriteString("/api/v1")
	for _, s := range lp.route {
		b.WriteString("/")
		b.WriteString(url.PathEscape(s))
	}
	return b.String()
}

// liveRecordsRoute parses _records/{type}[/_aggregate|_batch|_transaction].
// The type list, a single row and the writes are refused: a grid subscribes
// the reads it draws. The route wakes on writes to the type.
func liveRecordsRoute(segs []string) (livePath, liveRoute, bool, error) {
	lp := livePath{shape: liveRouteShape, route: segs}
	var rt liveRoute
	switch {
	case len(segs) < 2 || !isSafePathSegment(segs[1]) || strings.HasPrefix(segs[1], "_"):
		return livePath{}, liveRoute{}, true, fmt.Errorf("%w: invalid records path", errLivePath)
	case len(segs) == 2:
		rt = liveRouteRecordList
	case len(segs) == 3 && segs[2] == "_aggregate":
		rt = liveRouteRecordAgg
	case len(segs) == 3 && segs[2] == "_batch":
		rt = liveRouteRecordBatch
	case len(segs) == 3 && segs[2] == "_transaction":
		rt = liveRouteRecordTx
	default:
		return livePath{}, liveRoute{}, true, fmt.Errorf("%w: invalid records path", errLivePath)
	}
	lp.wakeTopic = records.Topic(segs[1])
	return lp, rt, true, nil
}

// liveDataRoute parses the routes of data outside the entity graph, which a
// write wakes by topic (live_wakes.go): git status, piles, records and
// comments.
func liveDataRoute(segs []string, meta *metamodel.Metamodel) (livePath, liveRoute, bool, error) {
	route := func(r liveRoute) (livePath, liveRoute, bool, error) {
		return livePath{shape: liveRouteShape, route: segs}, r, true, nil
	}
	refuse := func(why string) (livePath, liveRoute, bool, error) {
		return livePath{}, liveRoute{}, true, fmt.Errorf("%w: %s", errLivePath, why)
	}
	n := len(segs)
	switch segs[0] {
	case "_git":
		if n == 2 && segs[1] == "status" {
			lp, rt, ok, err := route(liveRouteNoKeys)
			lp.wakeTopic = gitTopic
			return lp, rt, ok, err
		}
	case "_piles":
		switch {
		case n == 1:
			return route(liveRouteWorld)
		case n == 2 && !strings.HasPrefix(segs[1], "_") && isSafePathSegment(segs[1]):
			return route(liveRouteWorld)
		}
		return refuse("invalid pile path")
	case "_records":
		return liveRecordsRoute(segs)
	case "_comments":
		if n == 3 && isSafePathSegment(segs[1]) && meta.HasEntityType(segs[1]) {
			if addr, ok := parseCommentAddress(segs[1], segs[2]); ok && checkLiveID(segs[2]) == nil {
				lp, rt, ok, err := route(liveRouteNoKeys)
				lp.wakeTopic = comments.Topic(addr.ref.ID)
				return lp, rt, ok, err
			}
		}
		return refuse("invalid comments path; subscribe to /_comments/{type}/{id}")
	}
	return refuse("not a live route")
}
