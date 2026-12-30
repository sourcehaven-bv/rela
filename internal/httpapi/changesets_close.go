package httpapi

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/Sourcehaven-BV/rela/internal/proposals"
	"github.com/Sourcehaven-BV/rela/internal/proposer"
	"github.com/Sourcehaven-BV/rela/internal/writemode"
)

type changesetCloser interface {
	ReviewSummary(context.Context, proposer.ReviewRows, string) (proposer.ReviewSummary, error)
	Close(context.Context, string) (int, error)
}

// SetChangesetCloser installs the close decision before serving requests.
// Nil: rejected. Leave unwired without a proposal store.
func SetChangesetCloser(a *App, c *proposer.Closer) error {
	if a == nil || c == nil {
		return errors.New("changeset close requires an app and closer")
	}
	a.closeChangeset = c
	return nil
}

//archplan:auth=required
func (a *App) serveCloseChangeset(w http.ResponseWriter, r *http.Request) bool {
	path, ok := strings.CutPrefix(r.URL.Path, changesetsPath+"/")
	if !ok || a.closeChangeset == nil {
		return false
	}
	id, ok := strings.CutSuffix(path, "/_close")
	if !ok || id == "" || strings.Contains(id, "/") {
		return false
	}
	if !allowMethod(w, r, http.MethodPost) {
		return true
	}
	count, err := a.closeChangeset.Close(r.Context(), id)
	var refused *writemode.RefusedError
	switch {
	case err == nil:
		writeV1JSON(w, http.StatusOK, struct {
			Rejected int `json:"rejected"`
		}{count})
	case errors.As(err, &refused):
		writeV1Error(w, r, http.StatusForbidden, "proposal_mode", writemode.Reason, "")
	case errors.Is(err, proposer.ErrReviewDenied):
		writeV1Error(w, r, http.StatusForbidden, "permission_required", proposer.ErrReviewDenied.Error(), "")
	case errors.Is(err, proposals.ErrConflict):
		writeV1Error(w, r, http.StatusConflict, "changeset_changed", "This changeset cannot be closed now", "")
	default:
		writeChangesetsError(w, r, err)
	}
	return true
}
