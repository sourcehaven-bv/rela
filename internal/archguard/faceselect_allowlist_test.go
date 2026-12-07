package archguard

// unselectedQueryAllowlist pins the EntityQuery literals that set no Faces
// (see unselectedQueries). It may only shrink; it is empty, and a literal
// completed by a helper before it runs is the only kind that may be added,
// with a reason (design A12 of TKT-KQXVF7).
var unselectedQueryAllowlist = map[string]allowed{}

// unselectedGraphQueryAllowlist pins the GraphQuery literals that set no
// Faces (see unselectedGraphQueries). It may only shrink.
var unselectedGraphQueryAllowlist = map[string]allowed{
	"internal/acl/managed.go": {1, "the flow run read query is an ACL read query template, like " +
		"readquery.go's; each executor stamps a selection onto a copy"},
	"internal/acl/readquery.go": {2, "the ACL read query is a template (conferred-only and " +
		"global-faces paths); each executor stamps a selection onto a copy"},
	"internal/appbuild/conditionlower.go": {6, "a lowered condition is a fragment (all six are \"no query\" " +
		"returns); the caller merges it into a selected query"},
	"internal/appbuild/queryscopes.go":  {1, "a \"no query\" return of the scope lowering"},
	"internal/httpapi/gantt_handler.go": {1, "completed by stampScope before it runs"},
	"internal/httpapi/listpushdown.go": {6, "one is completed by stampScope before it runs; two are " +
		"\"no query\" returns of the view condition lowering and three of the relation filter lowering"},
	"internal/httpapi/queryscope.go": {1, "a \"no query\" return of the scope lowering"},
	"internal/httpapi/scopedread.go": {1, "completed by stampScope before it runs"},
	"internal/visibility/rollup.go": {3, "\"no query\" returns of Rollups.gate (deny and error); " +
		"the query it returns sets Faces from the world"},
}

// trivialScopeAllowlist pins the store.TrivialScope calls outside the store
// and internal/worlds (see trivialScopeCalls). It may only shrink.
//
// Each entry names a site whose trivial scope is the generated default
// world by construction.
var trivialScopeAllowlist = map[string]allowed{
	"internal/appbuild/appbuildtest/fixture.go": {1, "test fixture: compiles no worlds (appbuildtest may " +
		"not import internal/worlds), so its reads serve the trivial default world"},
	"internal/httpapi/world.go": {1, "defaultWorldHandle: the generated default world, for a " +
		"context no request stamped and an App built without worlds"},
}
