package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strings"

	"github.com/Sourcehaven-BV/rela/internal/acl"
	entityPkg "github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/entitymanager"
	v1 "github.com/Sourcehaven-BV/rela/pkg/apiwire/v1"
)

// copyService is the copy capability this package needs, declared HERE at the
// call site rather than taken from entitymanager wholesale (TKT-WRLDAPI
// item 5).
//
// # Why not the EntityManager interface
//
// [entitymanager.EntityManager] is the ordinary-CRUD write contract — create,
// update, delete, patch. A copy is a distinct operation, so widening that
// shared interface for one consumer would force every implementer and test
// double to grow two methods they will never call. The precedent is one file
// over in the composition root: EntityManager goes in wide while
// `lua.WriteDeps.EntityManager` is the narrower `lua.Mutator`, satisfied
// structurally.
//
// # It is satisfied by the CONCRETE manager, deliberately
//
// [entitymanager.Manager.CopiesForSource] computes each offer's `Allowed` by
// running the manager's own unexported planning and authorization path — the
// same code the invoke uses. That is what makes the hint unable to drift from
// the write. A design in which this package computed invocability itself would
// type-check and would be exactly the RULING 11 defect: an affordance map that
// says one thing while the write path does another.
type copyService interface {
	// CopyState invokes a declared definition BY NAME. It authorizes
	// internally; callers must not pre-empt that with their own check.
	CopyState(ctx context.Context, req entitymanager.CopyRequest) (*entitymanager.CopyResult, error)
}

// copiesHandler serves the copy surface: list-by-source and invoke-by-name.
//
// # Nil is a WIRING BUG, not a mode
//
// The service is required at construction ([newCopiesHandler] rejects nil)
// rather than nil-checked per request, because the alternative renders a
// wiring failure as a VALID DOMAIN ANSWER: an empty offer list is exactly what
// a face with no declared copies returns, so a missing service would present
// as "the promote button never appears" and send someone hunting through
// schema.yaml for a definition that is correctly declared.
//
// That is the project's constructor rule ("never substitute a no-op or
// sentinel implementation silently — that defers the failure to a downstream
// symptom that is much harder to diagnose"), and it is the same shape as the
// silence-shaped defects this epic has been closing: a check, or a capability,
// whose absence looks like a legitimate result.
type copiesHandler struct {
	copies copyService
}

// newCopiesHandler builds the handler. Nil: rejected — see the type doc.
func newCopiesHandler(copies copyService) (*copiesHandler, error) {
	if copies == nil {
		return nil, errors.New("dataentry: newCopiesHandler: copy service must be non-nil")
	}
	return &copiesHandler{copies: copies}, nil
}

// wireCopies builds BOTH consumers of the copy capability from one manager:
// the `_copies` affordance accessor and the invoke handler. NewApp and the
// test rebind both call it, so a test app carries `_copies` exactly as
// production does — the two halves cannot drift, because there is one place
// that produces them.
//
// The concrete manager is required because Allowed must run the kernel's own
// unexported authorization path (see copyService); NewApp's signature already
// demands it, so there is no "not a manager" case to degrade on. edges gates
// the edges an invoke copies, and checks runs `guard.validations`. Nil:
// rejected for both.
func wireCopies(
	mgr *entitymanager.Manager, edges entitymanager.CopyEdgeGate, checks entitymanager.CopyChecker,
) (copyOffersFunc, *copiesHandler, error) {
	aff, err := entitymanager.NewCopyAffordances(mgr, edges, checks)
	if err != nil {
		return nil, nil, err
	}
	h, err := newCopiesHandler(aff)
	if err != nil {
		return nil, nil, err
	}
	return aff.CopiesForSource, h, nil
}

// copyEdgeGate is the [entitymanager.CopyEdgeGate] of the HTTP copy surface.
// It asks the questions a hand-made relation write asks, through the same
// functions: the peer read gate of [writeHandler.requireReadablePeers]
// ([visibleReader.readableTypes]) and the affordance gate over
// [affordanceService.relationSources]. A copy therefore skips exactly the
// edge creates and removals a PATCH would refuse.
//
// affordances is a closure because the affordance service is built after the
// copy surface and tests replace its resolver afterwards.
type copyEdgeGate struct {
	affordances func() affordanceService
	visible     visibleReader
}

// ReadablePeers implements [entitymanager.CopyEdgeGate] with one read-gate
// batch for every id.
func (g copyEdgeGate) ReadablePeers(ctx context.Context, ids []string) (map[string]bool, error) {
	types, err := g.visible.readableTypes(ctx, ids)
	if err != nil {
		return nil, err
	}
	out := make(map[string]bool, len(types))
	for id, typ := range types {
		out[id] = typ != ""
	}
	return out, nil
}

// RelationCreatable implements [entitymanager.CopyEdgeGate] with the
// creatable check of [writeHandler.handleV1CreateRelation].
func (g copyEdgeGate) RelationCreatable(ctx context.Context, target *entityPkg.Entity, relType string) (bool, error) {
	return g.relationOpAllowed(ctx, target, relType, RelationOpCreate)
}

// RelationRemovable implements [entitymanager.CopyEdgeGate] with the
// removable check of [writeHandler.handleV1DeleteRelation].
func (g copyEdgeGate) RelationRemovable(ctx context.Context, target *entityPkg.Entity, relType string) (bool, error) {
	return g.relationOpAllowed(ctx, target, relType, RelationOpRemove)
}

// relationOpAllowed runs the affordance gate for op on an outgoing relType
// edge of target, the copy target and the path entity of the edge. An
// outgoing edge's sources do not depend on the peer, so no peer is named.
func (g copyEdgeGate) relationOpAllowed(
	ctx context.Context, target *entityPkg.Entity, relType string, op RelationOp,
) (bool, error) {
	svc := g.affordances()
	sources, err := svc.relationSources(ctx, target, entityPkg.Ref{}, string(DirectionOutgoing), relType)
	if err != nil {
		return false, err
	}
	_, denial := svc.relationOpDenial(ctx, sources, relType, op)
	return denial == nil, nil
}

// handleV1Copies routes `/api/v1/_copies…`.
//
//	POST /_copies/{name}   invoke a definition by name
//
// There is NO list endpoint. Copy offers ride the entity (detail) response
// alongside `_actions`, the way every other affordance in this app is
// delivered — computed at read time from data the client already fetched,
// rather than requiring it to construct a separate lookup key. An earlier
// revision shipped a `GET /_copies`; it was removed because a second endpoint
// for one affordance is the odd shape, not the norm.
//
//archplan:auth=authz
func (h *copiesHandler) handleV1Copies(w http.ResponseWriter, r *http.Request) {
	rest := strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/v1/_copies"), "/")
	switch {
	case r.Method == http.MethodPost && rest != "":
		h.invoke(w, r, rest)
	case r.Method == http.MethodOptions:
		w.Header().Set("Allow", "POST, OPTIONS")
		w.WriteHeader(http.StatusNoContent)
	default:
		writeV1Error(w, r, http.StatusMethodNotAllowed, "method_not_allowed",
			"Method not allowed",
			"POST /_copies/{name} invokes a declared copy; offers ride the entity response")
	}
}

// copyInvokeRequest is the invoke body. It names a DEFINITION and the entities
// it applies to — never a definition's contents.
//
// That is the transforms-registry precedent: a request may choose a registered
// NAME, never supply the thing itself. If a caller could describe a copy, they
// could describe one whose guard is convenient, and the guard system would be
// decorative. [entitymanager.CopyRequest] is three strings for the same
// reason, so this shape is enforced by the type it maps onto.
type copyInvokeRequest struct {
	ExpectedProjection string  `json:"expected_projection,omitempty"`
	RefreshSnapshots   bool    `json:"refresh_snapshots,omitempty"`
	Preview            bool    `json:"preview,omitempty"`
	ExpectedPayload    *string `json:"expected_payload,omitempty"`
	ExpectedSequence   *int    `json:"expected_sequence,omitempty"`
	SourceID           string  `json:"source_id"`
	// TargetID is required for a CROSS-ENTITY copy and must be empty for a
	// same-entity one, whose target is the source by construction. The kernel
	// validates this; the field is here so a caller can express it.
	TargetID string `json:"target_id,omitempty"`
}

// invoke executes a declared copy. It does not re-check the guard:
// [entitymanager.Manager.CopyState] authorizes internally, and a second check
// could disagree. It translates the verdict: [acl.ForbiddenError] is 403
// naming the rule; [entitymanager.ErrCopySourceMissing] is 404,
// indistinguishable from an absent entity, so this is no existence oracle;
// request-shape sentinels and validation failures are 422; anything else is a
// logged 500 with a generic detail, so backend internals do not leak.
func (h *copiesHandler) invoke(w http.ResponseWriter, r *http.Request, name string) {
	if strings.Contains(name, "/") {
		writeV1Error(w, r, http.StatusNotFound, "not_found",
			"No such copy definition", name)
		return
	}
	var body copyInvokeRequest
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeV1Error(w, r, http.StatusBadRequest, "invalid_json",
			"Request body is not valid JSON", err.Error())
		return
	}
	if body.SourceID == "" {
		writeV1Error(w, r, http.StatusBadRequest, "invalid_request",
			"source_id is required", "")
		return
	}

	res, err := h.copies.CopyState(r.Context(), entitymanager.CopyRequest{
		ExpectedProjection: body.ExpectedProjection, RefreshSnapshots: body.RefreshSnapshots, ExpectedSequence: body.ExpectedSequence, Preview: body.Preview, ExpectedPayload: body.ExpectedPayload,
		Definition: name,
		SourceID:   body.SourceID,
		TargetID:   body.TargetID,
	})
	if err != nil {
		writeCopyError(w, r, err)
		return
	}

	if res == nil || res.Entity == nil {
		writeV1Error(w, r, http.StatusInternalServerError, "copy_failed",
			"Copy returned no result", "")
		return
	}
	out := v1.CopyResult{
		Preview: res.Preview,
		Version: res.Version, Sequence: res.Sequence,
		Definition: res.Definition,
		EntityID:   res.Entity.ID,
		Face:       res.Entity.Face.String(),
		Created:    res.Created,
	}
	if res.Version > 0 {
		out.Reference = entityPkg.VersionRef{Ref: res.Entity.Ref(), Version: res.Version}.String()
	}
	if res.FollowUpErr != nil {
		logInternalError(r, "copy_follow_up_failed", res.FollowUpErr)
		out.Warnings = append(out.Warnings, v1.Warning{
			Code:   warnCopyFollowUpFailed,
			Detail: "the copy was written; an automation step after it failed",
		})
	}
	writeV1JSON(w, http.StatusOK, out)
}

// warnCopyFollowUpFailed is the warning for a copy that was written but whose
// automation side effects failed after.
const warnCopyFollowUpFailed = "follow_up_failed"

// writeCopyError renders a kernel error. See [copiesHandler.invoke] for why
// the mapping is asymmetric.
func writeCopyError(w http.ResponseWriter, r *http.Request, err error) {
	if writeSnapshotError(w, r, err) {
		return
	}
	var forbidden *acl.ForbiddenError
	if errors.As(err, &forbidden) {
		if writeIdentityFaultDeny(w, r, forbidden) {
			return
		}
		writeV1Error(w, r, http.StatusForbidden, "forbidden",
			"Not permitted", forbidden.Decision.Reason)
		return
	}
	if writeFieldWriteRefused(w, r, err) {
		return
	}
	if errors.Is(err, entitymanager.ErrCopySourceMissing) {
		writeV1Error(w, r, http.StatusNotFound, "not_found",
			entityNotFoundTitle, "")
		return
	}
	if errors.Is(err, entitymanager.ErrEntityAlreadyExists) {
		writeV1Error(w, r, http.StatusConflict, "conflict",
			"Copy could not be applied", "the target id is already taken")
		return
	}
	for _, sentinel := range []error{
		entitymanager.ErrUnknownCopy, entitymanager.ErrCopyTargetRequired,
		entitymanager.ErrCopyTargetNotAllowed, entitymanager.ErrCopyTargetTypeMismatch,
	} {
		if errors.Is(err, sentinel) {
			writeV1Error(w, r, http.StatusUnprocessableEntity, "copy_failed",
				"Copy could not be applied", err.Error())
			return
		}
	}
	var verr *entitymanager.ValidationError
	if errors.As(err, &verr) {
		writeV1Error(w, r, http.StatusUnprocessableEntity, "validation_failed",
			"Copy target fails validation", verr.Error())
		return
	}
	if checked, ok := errors.AsType[*entitymanager.CopyCheckError](err); ok {
		writeCopyGuardFailed(w, r, checked)
		return
	}
	slog.Error("dataentry: copy invoke failed", "err", err)
	writeV1Error(w, r, http.StatusInternalServerError, "copy_failed",
		"Copy could not be applied", "check server logs")
}

// writeCopyGuardFailed answers a copy refused by its `guard.validations`
// with 422 `copy_guard_failed` and one error per finding: code `rule` for a
// violation or `rule_unchecked` for a rule that could not be judged, the
// rule's name as detail, and the message to show. The pointer is empty
// because a copy request carries no properties.
func writeCopyGuardFailed(w http.ResponseWriter, r *http.Request, checked *entitymanager.CopyCheckError) {
	problem := v1.Error{
		Type:     "https://rela.dev/errors/copy_guard_failed",
		Title:    "Copy refused",
		Status:   http.StatusUnprocessableEntity,
		Detail:   "the source does not meet the rules this copy requires",
		Instance: r.URL.Path,
		Errors:   make([]v1.FieldError, 0, len(checked.Findings)),
	}
	for _, f := range checked.Findings {
		code := "rule"
		if f.Unchecked {
			code = "rule_unchecked"
		}
		problem.Errors = append(problem.Errors, v1.FieldError{
			Code: code, Detail: f.Rule, Message: f.Message,
		})
	}
	w.Header().Set("Content-Type", "application/problem+json")
	w.WriteHeader(http.StatusUnprocessableEntity)
	_ = json.NewEncoder(w).Encode(problem)
}

// registerCopyRoutes mounts the copy surface when it is wired.
//
// Registration is CONDITIONAL because the handler is only built when the
// entity manager satisfies [copyService] — every production manager does, but
// a test double or an embedding caller's stub may not. An unmounted route
// 404s, which is the honest answer for a capability this build does not have:
// the alternative, a mounted route holding a nil service, is the
// wiring-bug-as-domain-answer shape the handler's doc rejects.
func (a *App) registerCopyRoutes(mux *http.ServeMux) {
	if a.copies == nil {
		return
	}
	mux.HandleFunc("/api/v1/_copies", a.copies.handleV1Copies)
	mux.HandleFunc("/api/v1/_copies/", a.copies.handleV1Copies)
}

func writeSnapshotError(w http.ResponseWriter, r *http.Request, err error) bool {
	if errors.Is(err, entitymanager.ErrProjection) {
		writeV1Error(w, r, 422, "projection_invalid", "Projection refused", "Check selected fields, membership and approved version")
		return true
	}
	if errors.Is(err, entitymanager.ErrSnapshotConflict) {
		writeV1Error(w, r, 409, "snapshot_conflict", "The source or target changed", "Refresh before creating a snapshot")
		return true
	}
	return false
}
