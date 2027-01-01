package httpapi

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	entityPkg "github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/proposals"
	"github.com/Sourcehaven-BV/rela/internal/proposer"
	"github.com/Sourcehaven-BV/rela/internal/visibility"
	v1 "github.com/Sourcehaven-BV/rela/pkg/apiwire/v1"
)

// changesetsPath is the root of the changeset routes. The mine and llm routes
// show the proposer view. Reviewers use the changeset ID directly.
const (
	changesetsPath     = "/api/v1/_changesets"
	ownChangesetsPath  = changesetsPath + "/mine"
	changesetsNotFound = "Not found"
)

// ChangesetReader is what the proposer routes read: the caller's own
// changesets, judged by [proposer.Writer]'s ownership rule (same identity and
// source), so the MCP tools and these routes agree.
type ChangesetReader interface {
	List(ctx context.Context, source, after string) ([]proposer.Summary, string, error)
	Describe(
		ctx context.Context, rows proposer.RowReader, source, id string,
	) (proposer.Summary, []proposer.Change, error)
}

// changesetResolver resolves headers in a world, as the row gate allows.
type changesetResolver interface {
	ResolveHeadersErr(
		ctx context.Context, w visibility.World, refs []entityPkg.Ref,
	) (map[entityPkg.Ref]visibility.ResolvedHeader, error)
}

// changesetsHandler owns the changeset routes (TKT-45J3MAF). Nil until
// [SetChangesets], which is the "feature absent" signal; its methods accept a
// nil receiver.
type changesetsHandler struct {
	reader   ChangesetReader
	resolver changesetResolver
}

// SetChangesets installs the reader of the proposer routes. The changesets
// read are those proposed over the remote MCP endpoint by the same user,
// organization, principal type and scopes; toolForPath gives these routes the
// MCP tool so the keys match. No client id is in the key. A package function
// to keep App small. Call it before serving.
//
// Nil: rejected — a deployment without a proposal store does not call it.
func SetChangesets(a *App, reader ChangesetReader) error {
	if reader == nil {
		return errors.New("dataentry: SetChangesets requires a reader")
	}
	r, err := visibility.NewPolicyReader(ctxRowGate{}, appRedactor(a), a.store, familiesOption(a))
	if err != nil {
		return fmt.Errorf("dataentry: SetChangesets: %w", err)
	}
	a.changesets = &changesetsHandler{reader: reader, resolver: r.Resolver()}
	return nil
}

// handleV1Changesets serves GET /_changesets/mine, one page of the caller's
// changesets, and GET /_changesets/mine/{id}, one with its ops. They are
// reads, so a client in proposal mode may use them to see what it proposed.
// A changeset that is not the caller's is the same 404 as a missing one.
//
//archplan:auth=required
func (h *changesetsHandler) handleV1Changesets(w http.ResponseWriter, r *http.Request) {
	if h == nil || h.reader == nil {
		writeV1Error(w, r, http.StatusNotFound, "not_found", changesetsNotFound, "")
		return
	}
	source := proposer.SourceRemoteMCP
	rest, ok := strings.CutPrefix(r.URL.Path, ownChangesetsPath)
	if strings.HasPrefix(r.URL.Path, ownLLMChangesetsPath) {
		rest, ok = strings.CutPrefix(r.URL.Path, ownLLMChangesetsPath)
		source = fieldProposalSource
	}
	if !ok || rest != "" && !strings.HasPrefix(rest, "/") {
		writeV1Error(w, r, http.StatusNotFound, "not_found", changesetsNotFound, "")
		return
	}
	id := strings.Trim(rest, "/")
	switch {
	case strings.Contains(id, "/"):
		writeV1Error(w, r, http.StatusNotFound, "not_found", changesetsNotFound, "")
	case !allowMethod(w, r, http.MethodGet):
	case id == "":
		h.list(w, r, source)
	default:
		h.describe(w, r, source, id)
	}
}

func (h *changesetsHandler) list(w http.ResponseWriter, r *http.Request, source string) {
	found, next, err := h.reader.List(r.Context(), source, r.URL.Query().Get("after"))
	if err != nil {
		writeChangesetsError(w, r, err)
		return
	}
	out := v1.ChangesetList{Changesets: make([]v1.ChangesetSummary, len(found)), NextCursor: next}
	for i, s := range found {
		out.Changesets[i] = changesetSummaryWire(s)
	}
	writeV1JSON(w, http.StatusOK, out)
}

func (h *changesetsHandler) describe(w http.ResponseWriter, r *http.Request, source, id string) {
	sum, changes, err := h.reader.Describe(r.Context(), worldRows{h.resolver}, source, id)
	if err != nil {
		writeChangesetsError(w, r, err)
		return
	}
	writeV1JSON(w, http.StatusOK, v1.Changeset{
		ChangesetSummary: changesetSummaryWire(sum), Ops: changeMetadata(changes),
	})
}

func changeMetadata(changes []proposer.Change) []v1.ChangesetOp {
	ops := make([]v1.ChangesetOp, len(changes))
	for i, c := range changes {
		props := c.PropertyNames
		if props == nil {
			props = []string{}
		}
		ops[i] = v1.ChangesetOp{
			Seq: c.Op, Kind: c.Kind, Type: c.Type, Target: c.Target, Properties: props, Body: c.ChangesBody,
			State: string(c.State),
		}
	}
	return ops
}

func changesetSummaryWire(s proposer.Summary) v1.ChangesetSummary {
	return v1.ChangesetSummary{
		ID: s.ID, Status: string(s.Status), Changes: s.Changes,
		Created: s.Created.UTC().Format(time.RFC3339), Expires: s.Expires.UTC().Format(time.RFC3339),
	}
}

// worldRows reads headers in the request's world, as [proposer.RowReader].
type worldRows struct{ res changesetResolver }

func (w worldRows) ResolveHeadersErr(
	ctx context.Context, refs []entityPkg.Ref,
) (map[entityPkg.Ref]visibility.ResolvedHeader, error) {
	return w.res.ResolveHeadersErr(ctx, worldFromContext(ctx).visibility(), refs)
}

// writeChangesetsError maps an error of [ChangesetReader]. A changeset that is
// missing, expired or another caller's is one 404.
func writeChangesetsError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, context.Canceled):
		return
	case errors.Is(err, proposer.ErrNoPrincipal):
		writeV1Error(w, r, http.StatusForbidden, "no_identity", "Changesets need a signed-in user", "")
	case errors.Is(err, proposals.ErrNotFound):
		writeV1Error(w, r, http.StatusNotFound, "not_found", changesetsNotFound, "")
	case errors.Is(err, proposals.ErrInvalid):
		writeV1Error(w, r, http.StatusBadRequest, "invalid_request", "Invalid cursor",
			"this page does not exist; start again at the first page")
	default:
		slog.WarnContext(r.Context(), "dataentry: changesets request failed", "err", err)
		writeV1Error(w, r, http.StatusInternalServerError, "changesets_failed", "Changesets request failed",
			"check server logs")
	}
}
