package httpapi

import (
	"net/http"
	"strings"

	"github.com/Sourcehaven-BV/rela/internal/audit"
	"github.com/Sourcehaven-BV/rela/internal/writemode"
)

// refuseLiveWrites refuses a request that could write when the caller is in
// proposal mode. It runs inside attachACLRequest, which sets the mode.
//
// It admits by method and by route, never by what a handler would do, so a
// new route with a writing method is refused until someone adds it to
// [computesOnly]. A read method whose handler runs a script is covered below
// this layer: the script's write bindings and the entity manager refuse.
func refuseLiveWrites(next http.Handler, a *App) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !writeModeAdmits(a, r) {
			writeModeRefused(w, r, a.auditSink)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// writeModeAdmits reports whether the caller's write mode lets r through.
//
//archplan:guard=authz reason="refuses every write of a client in proposal mode"
func writeModeAdmits(a *App, r *http.Request) bool {
	return writemode.From(r.Context()) == writemode.Live || readsOnly(r.Method) || computesOnly(a, r)
}

// readsOnly reports whether method only reads, the CalDAV read methods
// included.
func readsOnly(method string) bool {
	return isReadMethod(method) || method == "PROPFIND" || method == "REPORT"
}

// computesOnly reports whether r is one of the requests that change nothing
// although their method says they may: a dry-run create, a reconcile, the
// subscriptions of the caller's own event stream, and the MCP endpoint, which
// refuses per tool. It matches the exact route: another route ignores
// `dry_run` and would write.
func computesOnly(a *App, r *http.Request) bool {
	path := r.URL.Path
	switch r.Method {
	case http.MethodPost:
		return path == reconcilePath || path == MCPPath || (isDryRun(r) && isCollectionPath(a, path))
	case http.MethodPut:
		return strings.HasPrefix(path, eventStreamPrefix)
	default:
		return false
	}
}

// eventStreamPrefix is the path of one event stream's subscriptions, which
// only live.handlePut serves.
const eventStreamPrefix = "/api/v1/_events/"

// isDryRun reports whether a collection create only validates.
func isDryRun(r *http.Request) bool { return r.URL.Query().Get("dry_run") == "true" }

// isCollectionPath reports whether handleV1DynamicRoutes sends path to the
// entity collection handler.
func isCollectionPath(a *App, path string) bool {
	rest, ok := strings.CutPrefix(path, "/api/v1/")
	if !ok || strings.HasPrefix(rest, "_") {
		return false
	}
	plural := strings.Trim(rest, "/")
	return plural != "" && !strings.Contains(plural, "/") && entityTypeForPlural(a.State().Meta, plural) != ""
}

// writeModeRefused answers 403 and records the attempt. The record names the
// method and the path, not the query.
func writeModeRefused(w http.ResponseWriter, r *http.Request, sink audit.Audit) {
	if sink != nil {
		sink.Record(audit.WriteModeRefusal(r.Context(), "http:"+r.Method+" "+r.URL.Path))
	}
	writeV1Error(w, r, http.StatusForbidden, "proposal_mode", "This client may not write live", writemode.Reason)
}
