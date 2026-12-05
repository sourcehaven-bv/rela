package httpapi

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"

	"github.com/Sourcehaven-BV/rela/internal/access"
	"github.com/Sourcehaven-BV/rela/internal/acl"
	"github.com/Sourcehaven-BV/rela/internal/dataentryconfig"
	"github.com/Sourcehaven-BV/rela/internal/lua"
	v1 "github.com/Sourcehaven-BV/rela/pkg/apiwire/v1"
)

// gateDocumentPermission enforces a document's optional `permission:`. It
// returns nil when the permission is absent or held, else the 403 denial
// naming the document. A document without one is ungated: content is bounded
// by the ACL-gated reader the render uses, not by this check. The deny names
// the document because config keys are not secret. It runs before any
// renderer, so an unauthorized caller cannot trigger an expensive render.
//
//archplan:guard=authz reason="checks the document's config-declared permission"
func gateDocumentPermission(ctx context.Context, docName string, docCfg dataentryconfig.DocumentConfig) error {
	if docCfg.Permission == "" {
		return nil
	}
	if readGateFromContext(ctx).HoldsPermission(ctx, docCfg.Permission) {
		return nil
	}
	return deny(http.StatusForbidden, "permission_required",
		fmt.Sprintf("document %q requires the %q permission", docName, docCfg.Permission))
}

// authorizeElevatedDocument is the boundary for a document that declares
// allow_acl_bypass, and must pass in addition to gateDocumentPermission. The
// read gate returns nopReadGate under NopACL and ReadOnlyACL, whose
// HoldsPermission is true, so a check on it alone FAILS OPEN. This keys on
// the ACL implementation instead ([access.Mode.PermitsElevatedRead]) and
// denies under NopACL too.
//
//archplan:guard=authz reason="boundary for an elevated document, keyed on the ACL implementation"
func authorizeElevatedDocument(
	ctx context.Context, aclImpl acl.ACL, docCfg dataentryconfig.DocumentConfig,
) bool {
	if !docCfg.AllowACLBypass.Enabled() {
		return true
	}
	return access.ModeOf(aclImpl).PermitsElevatedRead(ctx, readGateFromContext(ctx), docCfg.Permission)
}

// gateElevatedDocument applies authorizeElevatedDocument and returns the
// denial. Split from the predicate so the decision stays testable on its own.
//
// The deny names the document and the permission for the same reason
// gateDocumentPermission does: which documents exist is config, not a secret.
func gateElevatedDocument(
	ctx context.Context, aclImpl acl.ACL, docName string, docCfg dataentryconfig.DocumentConfig,
) error {
	if authorizeElevatedDocument(ctx, aclImpl, docCfg) {
		return nil
	}
	return deny(http.StatusForbidden, "permission_required",
		fmt.Sprintf("document %q reads with elevated privileges and requires the %q permission "+
			"under a configured acl.yaml", docName, docCfg.Permission))
}

// handleV1StandaloneDocument handles GET /api/v1/_documents/{docName} — the
// entity-less path shape, serving a document declared without an
// `entity_type:` (TKT-M1AX6P). Its content is company-wide (e.g. a sales
// report aggregated across many types) rather than about one entity, so there
// is no entry id in the URL and rela.document.entry_id is nil.
//
// docName is the raw first path segment; it may be empty when the caller hit
// /api/v1/_documents/ with no name at all.
//
// A plain function taking *App rather than a method on it: App sits on its
// plimsoll load line (see the directive on the type), and this is a leaf
// handler with no reason to widen App's surface.
func handleV1StandaloneDocument(a *App, w http.ResponseWriter, r *http.Request, docName string) {
	resolved, ok := resolveStandaloneDocument(a, w, r, docName)
	if !ok {
		return
	}

	returnPath := isSafeReturnPath(r.URL.Query().Get("return_to"))
	markdown, ok := documentWantsMarkdown(w, r)
	if !ok {
		return
	}

	render := a.documents.RenderStandalone
	if markdown {
		render = a.documents.RenderStandaloneMarkdown
	}
	content, err := render(r.Context(), resolved.cfg)
	if err != nil {
		var se *lua.ScriptError
		if errors.As(err, &se) {
			correlationID := newCorrelationID()
			slog.Warn("standalone document render failed",
				"document", docName, "correlation", correlationID, "error", err)
			writeV1ScriptError(w, se, a.allowFullScriptDetail(r), correlationID)
			return
		}
		writeInternalError(w, r, "render_failed", "Document rendering failed", err)
		return
	}

	resp := v1.DocumentResponse{Cached: false, EntityIDs: []string{}}
	if markdown {
		resp.Markdown = content
	} else {
		resp.HTML = RewriteDocumentLinks(content, returnPath, nil)
	}
	writeV1JSON(w, http.StatusOK, resp)
}
