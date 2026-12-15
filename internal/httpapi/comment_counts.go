package httpapi

import (
	"context"
	"log/slog"
	"net/http"
	"strconv"

	"github.com/Sourcehaven-BV/rela/internal/acl"
	"github.com/Sourcehaven-BV/rela/internal/comments"
	entityPkg "github.com/Sourcehaven-BV/rela/internal/entity"
	v1 "github.com/Sourcehaven-BV/rela/pkg/apiwire/v1"
)

// commentCountsParam asks a collection response to carry each row's comment
// count (TKT-WA25G2). Off by default: only a kanban card that shows the count
// asks for it.
const commentCountsParam = "comment_counts"

// wantCommentCounts reports whether the request opted into comment counts.
// Anything but a parseable true is false.
func wantCommentCounts(query map[string][]string) bool {
	v, _ := strconv.ParseBool(queryGet(query, commentCountsParam))
	return v
}

// serveListRowExtras fills the per-page values a list row carries beyond its
// entity: the owner and the lease always, the comment count and the busy
// channels on request, and the computed group when the request names a
// list. It reports false after writing the error response.
func serveListRowExtras(
	w http.ResponseWriter, r *http.Request, a *App, query map[string][]string,
	rows []*entityPkg.Entity, data []v1.Entity,
) bool {
	if !serveOwners(w, r, a, rows, data) {
		return false
	}
	if wantCommentCounts(query) {
		a.comments.serveCommentCounts(r.Context(), rows, data)
	}
	if typ := wantBusy(query); typ != "" {
		serveRowBusy(r.Context(), channelsBusy(a.channels), typ, rows, data)
	}
	a.leases.serveRowLeases(r.Context(), rows, data)
	if want := listRollups(query); want != nil {
		serveRowRollups(r.Context(), newRollupSource(a), rows, data, want)
	}
	return serveListGroups(w, r, a, query, rows, data)
}

// serveCommentCounts sets the comment count on each row in data, parallel to
// rows. A failed count is logged and leaves every count absent.
//
// The rows already passed the read gate. `comment:read` is judged once per
// page through the global roles, to avoid per-row store reads; this fails
// closed, so a principal holding it only through a local role sees no counts.
func (h *commentsHandler) serveCommentCounts(ctx context.Context, rows []*entityPkg.Entity, data []v1.Entity) {
	if h.svc == nil {
		return
	}
	readable := h.commentsReadable(ctx, rows)
	policy := h.commentPolicy()
	targets := make([]comments.Target, 0, len(rows))
	at := make([]int, 0, len(rows))
	for i, e := range rows {
		if policy.Commentable(e.Type) && readable(e.ID) {
			targets = append(targets, comments.Target{Type: e.Type, ID: e.ID, Face: e.Face})
			at = append(at, i)
		}
	}
	if len(targets) == 0 {
		return
	}
	counts, err := h.svc.Count(ctx, targets)
	if err != nil {
		slog.WarnContext(ctx, "dataentry: counting comments failed; _comment_count omitted", "err", err)
		return
	}
	for j, t := range targets {
		n := counts[t.Key()]
		data[at[j]].CommentCount = &n
	}
}

// commentsReadable returns which of rows the principal holds `comment:read`
// on through a global role. With no declarative policy the comment routes are
// open, so this is too; with one but no request ACL on ctx it fails closed,
// as [commentPermissionGate] does.
func (h *commentsHandler) commentsReadable(ctx context.Context, rows []*entityPkg.Entity) func(id string) bool {
	none := func(string) bool { return false }
	policy, active := h.aclPolicy()
	if !active {
		return func(string) bool { return true }
	}
	if policy == nil {
		return none
	}
	req, err := policy.RequestFrom(ctx)
	if err != nil {
		return none
	}
	ids := make([]string, len(rows))
	for i, e := range rows {
		ids[i] = e.ID
	}
	held := acl.RowsWithGlobalPermission(ctx, req, acl.PermCommentRead, ids)
	return func(id string) bool { return held[id] }
}
