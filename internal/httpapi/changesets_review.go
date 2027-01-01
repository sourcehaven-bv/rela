package httpapi

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"

	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/store"

	"github.com/Sourcehaven-BV/rela/internal/proposals"
	"github.com/Sourcehaven-BV/rela/internal/proposer"
	v1 "github.com/Sourcehaven-BV/rela/pkg/apiwire/v1"
)

func reviewerSummaryPath(path string) bool {
	id, ok := strings.CutPrefix(path, changesetsPath+"/")
	return ok && proposals.CheckID(id) == nil
}

//archplan:auth=required
func serveReviewSummary(a *App, w http.ResponseWriter, r *http.Request) bool {
	id := strings.TrimPrefix(r.URL.Path, changesetsPath+"/")
	if a.closeChangeset == nil || a.changesets == nil || proposals.CheckID(id) != nil {
		return false
	}
	if !allowMethod(w, r, http.MethodGet) {
		return true
	}
	if worldFromContext(r.Context()).blocksAllReads() {
		writeChangesetsError(w, r, proposals.ErrNotFound)
		return true
	}
	summary, err := a.closeChangeset.ReviewSummary(r.Context(), worldRows{a.changesets.resolver}, id)
	switch {
	case errors.Is(err, proposer.ErrSummaryDenied):
		writeV1Error(w, r, http.StatusForbidden, "permission_required", proposer.ErrSummaryDenied.Error(), "")
	case err != nil:
		writeChangesetsError(w, r, err)
	default:
		writeV1JSON(w, http.StatusOK, v1.ChangesetReview{
			ID: summary.ID, Ops: changeMetadata(summary.Changes), Hidden: summary.Hidden,
		})
	}
	return true
}

func (worldRows) AdmitsCandidate(ctx context.Context, typ string, face entity.Face) bool {
	w := worldFromContext(ctx)
	if w.denied || !w.scope.IsSet() {
		return false
	}
	rule, scoped := w.scope.For(typ)
	if !scoped {
		return face.IsImplicit()
	}
	return slices.Contains(rule.Chain, face) || face.IsImplicit() && rule.Fallback == store.FallbackDefaultState
}
