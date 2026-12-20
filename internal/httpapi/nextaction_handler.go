package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/Sourcehaven-BV/rela/internal/dataentryconfig"
	entityPkg "github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/metamodel"
	"github.com/Sourcehaven-BV/rela/internal/nextaction"
	"github.com/Sourcehaven-BV/rela/internal/principal"
	"github.com/Sourcehaven-BV/rela/internal/store"
	"github.com/Sourcehaven-BV/rela/internal/userstate"
)

const (
	// maxNextActionBodyBytes caps the feedback body. The payload is four
	// short strings; anything larger is a mistake or an attack.
	maxNextActionBodyBytes = 4 << 10

	// dismissHorizon is how long a dismissal suppresses a suggestion. Long
	// enough to read as "gone", finite so a dismissal cannot outlive the
	// config that produced it — a suppression with no expiry is the invisible
	// state per-entity muting was rejected for.
	dismissHorizon = 365 * 24 * time.Hour
)

// nextActionHandler owns /api/v1/_next_action and the ACL-gated candidate
// reads behind it. Extracted from App to take the cluster and its two fields
// (the per-user state and the condition compiler) off that god-object.
//
// The read collaborators are closures over App rather than captured values:
// test builders reassign App.queries, App.worlds, App.fieldResolver,
// App.affordances and App.visibleReader after construction, and a captured
// copy would go stale (the attachmentHandler idiom). Each is the narrowest
// shape the candidate path uses.
//
// userState and matchers are installed by [App.SetNextActions] before the
// app serves, and are not written afterwards.
type nextActionHandler struct {
	// schema is the reloadable snapshot. Each request takes it once.
	schema func() *Schema
	// defaultWorld names the world a source with no `source_world:` reads in.
	defaultWorld func() string
	worlds       func() WorldLookup
	queries      func() nextActionQueries
	fields       func() FieldVerdictResolver
	affordances  func() affordanceService
	// store is the UNGATED graph store: the count_ungated count and the
	// `related(...)` matcher (which gates through the ctx) use it.
	store func() store.GraphQueryer
	// scoped is the gated, query-scoped list read a gated count runs on.
	scoped func(ctx context.Context, typeName string, query map[string][]string) ([]*entityPkg.Entity, error)
	// inWorld is the gated single-entity read a context source runs on.
	inWorld func(ctx context.Context, entityType, id string) (*entityPkg.Entity, bool, error)
	// flowTasks answers a `source: flow_tasks` source.
	flowTasks func(
		ctx context.Context, meta *metamodel.Metamodel, src dataentryconfig.NextActionSource, want nextaction.Want,
	) ([]nextaction.Candidate, error)

	// userState backs the per-user snooze / mute / cooldown records. NOT
	// graph content: a snooze is a fact about one person's relationship to a
	// suggestion, and storing it as an entity would flood the audit log and
	// the postgres version sweep (cooldown alone writes on every render). Nil
	// when the deployment wires no backend — the endpoints then report "not
	// configured" rather than silently forgetting what users asked to hide.
	userState userstate.Store

	// matchers compiles a source's `condition:` into a predicate matcher.
	// Injected because the compiler lives above this package (it needs
	// predicatefns + the metamodel), the same way the composition root picks
	// the userstate backend while consumers take the seam.
	//
	// Takes the live config + metamodel rather than a prebuilt lookup: both
	// reload at runtime, and a lookup captured at boot would evaluate a stale
	// condition after an operator edits app.yaml. Nil when no
	// deployment wired it — sources declaring a condition then fail engine
	// construction rather than silently matching everything.
	matchers NextActionMatcherFunc
}

// nextActionQueries is the slice of the search-query pipeline the candidate
// and pick_one reads use.
type nextActionQueries interface {
	executeQueryWith(ctx context.Context, query string, opts queryOptions) ([]*entityPkg.Entity, error)
	executeQueryCut(ctx context.Context, query string, opts queryOptions) ([]*entityPkg.Entity, bool, error)
}

// newNextActionHandler wires the handler to app's live collaborators. The
// state backend and condition compiler start unset; see [App.SetNextActions].
func newNextActionHandler(app *App) *nextActionHandler {
	return &nextActionHandler{
		schema:       app.State,
		defaultWorld: func() string { return effectiveDefaultWorld(app) },
		worlds:       func() WorldLookup { return app.worlds },
		queries:      func() nextActionQueries { return app.queries },
		fields:       func() FieldVerdictResolver { return app.fieldResolver },
		affordances:  func() affordanceService { return app.affordances },
		store:        func() store.GraphQueryer { return app.store },
		scoped:       app.lists.scopedSortedEntities,
		inWorld: func(ctx context.Context, entityType, id string) (*entityPkg.Entity, bool, error) {
			return app.visibleReader.inWorld(ctx, entityType, id)
		},
		flowTasks: flowTaskSource{app: app}.candidates,
	}
}

// nextActionResponse is the wire shape for GET /api/v1/_next_action.
//
// A deliberately thin envelope: `suggestion` is null when nothing is owed,
// rather than the endpoint 404ing. "Nothing to suggest" is a normal, frequent
// answer for an advisory surface — a well-configured system is quiet most of
// the time — and an error status would push callers into treating silence as
// a failure.
type nextActionResponse struct {
	Suggestion *nextActionWire `json:"suggestion"`
	// ContextType names the entity type whose changes can change the answer
	// for this page: set when a context source can apply here. The client
	// re-resolves on a change of that type and of no other, so a page that no
	// context source is about never refreshes on graph changes.
	ContextType string `json:"context_type,omitempty"`
	// RefreshTypes are all the entity types whose changes can change the
	// answer: the context type above, and the flow run type when a
	// flow_tasks source can apply here. It supersedes ContextType.
	RefreshTypes []string `json:"refresh_types,omitempty"`
}

// nextActionWire is one suggestion as the SPA sees it.
type nextActionWire struct {
	Source   string `json:"source"`
	Band     string `json:"band"`
	EntityID string `json:"entity_id,omitempty"`
	// Variant carries the source's key_props values. The client MUST echo it
	// back on feedback: it is part of the suggestion key, so a snooze stored
	// without it lands under a different key than the one Resolve checks and
	// silently fails to suppress anything.
	//
	// Opaque to the client — it exists to be returned verbatim, not parsed.
	Variant string                            `json:"variant,omitempty"`
	Message string                            `json:"message"`
	Actions []dataentryconfig.NextActionOffer `json:"actions,omitempty"`
	// PickOptions carries the render-time options for any pick_one
	// affordance, keyed by that offer's index in Actions (as a string,
	// because JSON object keys are strings).
	//
	// Sent alongside the offers rather than embedded in them so the config
	// shape stays exactly what the operator wrote — the SPA reads the offer
	// for its kind and this map for its live contents.
	PickOptions map[string][]pickOptionWire `json:"pick_options,omitempty"`
}

// pickOptionWire is one option in a pick_one affordance.
type pickOptionWire struct {
	EntityID string `json:"entity_id"`
	Label    string `json:"label"`
}

// nextActionFeedbackRequest is the body of POST /api/v1/_next_action.
type nextActionFeedbackRequest struct {
	// Source and EntityID identify which suggestion is being answered. They
	// are echoed from the GET rather than trusted blindly — see the handler.
	Source   string `json:"source"`
	EntityID string `json:"entity_id,omitempty"`
	Variant  string `json:"variant,omitempty"`

	// Kind is one of: "snooze", "dismiss", "mute", "unmute", "shown", "seen".
	Kind string `json:"kind"`
	// Duration applies to snooze, e.g. "1d". Ignored otherwise.
	Duration string `json:"duration,omitempty"`
}

// handleV1NextAction serves the advisory suggestion surface.
//
// GET resolves the one suggestion to show; POST records the user's response
// (snooze / dismiss / mute / shown).
//
// The two are separate verbs on purpose. Resolving is a READ: a caller that
// previews or discards the result must not start a cooldown, so the clock
// only moves when the client explicitly reports the suggestion was shown.
func (h *nextActionHandler) handleV1NextAction(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		h.handleV1NextActionGet(w, r)
	case http.MethodPost:
		h.handleV1NextActionPost(w, r)
	default:
		writeV1Error(w, r, http.StatusMethodNotAllowed, "method_not_allowed", "Method not allowed", "")
	}
}

//archplan:auth=required reason="ACL-scoped list"
func (h *nextActionHandler) handleV1NextActionGet(w http.ResponseWriter, r *http.Request) {
	st := h.schema()
	if st.Cfg == nil {
		writeV1JSON(w, http.StatusOK, nextActionResponse{})
		return
	}
	page, known, pageErr := parseNextActionPage(r, st.Cfg, st.Meta)
	if pageErr != nil {
		writeV1Error(w, r, http.StatusBadRequest, "invalid_surface", "Unknown next-action surface",
			pageErr.Error())
		return
	}
	if !known || !page.enabled(st.Cfg) {
		writeV1JSON(w, http.StatusOK, nextActionResponse{})
		return
	}

	eng, scope, ok := h.engine(st, nextActionDisplayWorld(r.Context()), page, nextActionCurrent(r))
	if !ok {
		writeV1JSON(w, http.StatusOK, nextActionResponse{})
		return
	}

	ctx := r.Context()
	if scope != nil {
		scoped, err := scope(ctx)
		if err != nil {
			writeNextActionError(w, r, err)
			return
		}
		ctx = scoped
	}
	sug, found, err := eng.Resolve(ctx, nextActionUser(ctx), time.Now())
	if err != nil {
		writeNextActionError(w, r, err)
		return
	}
	refresh := page.refreshTypes(st.Cfg)
	contextType := ""
	if len(refresh) > 0 && refresh[0] != entityPkg.FlowRunType {
		contextType = refresh[0]
	}
	if !found {
		writeV1JSON(w, http.StatusOK, nextActionResponse{ContextType: contextType, RefreshTypes: refresh})
		return
	}

	writeV1JSON(w, http.StatusOK, nextActionResponse{
		ContextType: contextType, RefreshTypes: refresh, Suggestion: &nextActionWire{
			Source:      sug.Source,
			Band:        sug.Band,
			EntityID:    sug.EntityID,
			Variant:     sug.Key.Variant,
			Message:     sug.Message,
			Actions:     sug.Actions,
			PickOptions: pickOptionsWire(sug.PickOptions),
		}})
}

// writeNextActionError maps a resolve failure to a response. The one error
// this surface owns is an identity CONFLICT — the request carries a
// boundary-stamped identity and a principal that name different users — which
// is named so the operator can find the layer that disagrees rather than
// reading "search failed". (An unidentified caller on a per-user source is not
// an error at all: the engine skips that source, see
// nextaction.ErrIdentityRequired.) Everything else is the shared list-pipeline
// mapping. A free function: App is at its plimsoll method cap.
func writeNextActionError(w http.ResponseWriter, r *http.Request, err error) {
	if errors.Is(err, nextaction.ErrIdentityConflict) {
		slog.Warn("dataentry: next-action request carries disagreeing identities",
			"err", err, "path", r.URL.Path)
		writeV1Error(w, r, http.StatusInternalServerError, "next_action_identity_conflict",
			"The request's query identity disagrees with its principal",
			"an upstream layer stamped an identity for a different user than the request principal")
		return
	}
	writeListPipelineError(w, r, err)
}

// pickOptionsWire converts the engine's index-keyed options to the wire
// shape. Nil in, nil out — the field is omitempty so a suggestion without a
// pick_one carries nothing.
func pickOptionsWire(in map[int][]nextaction.PickOption) map[string][]pickOptionWire {
	if len(in) == 0 {
		return nil
	}
	out := make(map[string][]pickOptionWire, len(in))
	for idx, opts := range in {
		wire := make([]pickOptionWire, 0, len(opts))
		for _, o := range opts {
			wire = append(wire, pickOptionWire{EntityID: o.EntityID, Label: o.Label})
		}
		out[strconv.Itoa(idx)] = wire
	}
	return out
}

//archplan:auth=required reason="writes only the caller's own snoozes and mutes, keyed by principal"
func (h *nextActionHandler) handleV1NextActionPost(w http.ResponseWriter, r *http.Request) {
	state := h.userState
	if state == nil {
		writeV1Error(w, r, http.StatusNotImplemented, "not_configured",
			"Next-action state is not configured", "")
		return
	}

	var req nextActionFeedbackRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxNextActionBodyBytes)).Decode(&req); err != nil {
		writeV1Error(w, r, http.StatusBadRequest, "invalid_body", "Malformed request body", "")
		return
	}
	if req.Source == "" {
		writeV1Error(w, r, http.StatusBadRequest, "invalid_body", "source is required", "")
		return
	}
	src, known := h.schema().Cfg.NextActions[req.Source]
	if !known {
		writeV1Error(w, r, http.StatusBadRequest, "unknown_source",
			"Unknown next-action source", req.Source)
		return
	}

	ctx := r.Context()
	user := nextActionUser(ctx)
	key := userstate.Key{
		User:     user,
		Source:   req.Source,
		EntityID: req.EntityID,
		Variant:  req.Variant,
	}
	if src.ResolvedDeferScope() == dataentryconfig.DeferScopeSource {
		key.EntityID = ""
		key.Variant = ""
	}

	if err := applyNextActionFeedback(ctx, state, src, key, req); err != nil {
		if errors.Is(err, errInvalidFeedback) {
			writeV1Error(w, r, http.StatusBadRequest, "invalid_feedback", err.Error(), "")
			return
		}
		writeInternalError(w, r, "feedback_failed", "Failed to save feedback", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// nextActionUser is the key this request's snoozes and mutes are stored
// under. An unstamped principal yields principal.From's "unknown" sentinel,
// so all such requests share one bucket. That holds no entity content and is
// fine for a single-user deployment. It is never translated into a
// synthesized per-session id.
func nextActionUser(ctx context.Context) string {
	return principal.From(ctx).User
}

// applyNextActionFeedback records one user response.
//
// A context source records no impressions: the engine ignores them for it
// (see nextaction.Cooldown), and an entity page would write one on every
// visit. So "shown" is a no-op for it, and "seen" (the reader clicked "Seen
// it") snoozes it for the source's cooldown. For a query source "seen" is the
// no-op, because the impression already hides the suggestion.
func applyNextActionFeedback(
	ctx context.Context, state userstate.Store, src dataentryconfig.NextActionSource,
	key userstate.Key, req nextActionFeedbackRequest,
) error {
	now := time.Now()
	switch req.Kind {
	case "snooze":
		d, err := dataentryconfig.ParseNextActionDuration(req.Duration)
		if err != nil {
			return fmt.Errorf("%w: invalid snooze duration %q", errInvalidFeedback, req.Duration)
		}
		return state.SetSnooze(ctx, key, now.Add(d))

	case "dismiss":
		return state.SetSnooze(ctx, key, now.Add(dismissHorizon))

	case "mute":
		return state.SetMuted(ctx, key.User, key.Source, true)

	case "unmute":
		return state.SetMuted(ctx, key.User, key.Source, false)

	case "shown":
		if src.Context != "" {
			return nil
		}
		return state.MarkShown(ctx, key, now)

	case "seen":
		if src.Context == "" {
			return nil
		}
		return state.SetSnooze(ctx, key, now.Add(nextaction.Cooldown(src)))

	default:
		return fmt.Errorf("%w: unknown kind %q", errInvalidFeedback, req.Kind)
	}
}

// errInvalidFeedback marks a feedback request whose kind or duration is not
// one the server knows. Any other error from the state store is a server
// fault.
var errInvalidFeedback = errors.New("invalid feedback")

// nextActionDisplayWorld names the world this request is browsing, for the
// visible_worlds allow list.
//
// A DENIED world still yields its own name. The allow list is presentational,
// so a source scoped to that world is correctly not shown; withholding its
// content is the read gate's job and already happened. Reporting the default
// world here instead would show the reader default-world suggestions under a
// request that asked for another world.
func nextActionDisplayWorld(ctx context.Context) string {
	if name := worldFromContext(ctx).name; name != "" {
		return name
	}
	return metamodel.DefaultWorldName
}

// engine builds an engine for this request, or reports that the
// feature is not configured.
//
// Constructed per call rather than held on the handler because the CandidateFunc
// closes over nothing request-scoped — the ACL gate is read from the ctx
// passed to Resolve — and an Engine is a thin value over config plus two
// collaborators. If this ever becomes hot, cache the engine, never the
// suggestions (see nextaction.Engine.Resolve on why results must not be
// cached across principals).
func (h *nextActionHandler) engine(
	st *Schema, displayWorld string, page nextActionPage, current *userstate.Key,
) (*nextaction.Engine, NextActionRequestScope, bool) {
	cfg := st.Cfg
	if cfg == nil || len(cfg.NextActions) == 0 || h.userState == nil {
		return nil, nil, false
	}

	opts := []nextaction.Option{
		nextaction.WithOptions(h.options(st.Meta)),
		nextaction.WithDisplayWorld(displayWorld),
		nextaction.WithSourceFilter(page.keeps),
		nextaction.WithCurrent(current),
		nextaction.WithValueFormatter(nextActionValueFormatter(st.Meta)),
	}
	var (
		lookup nextaction.MatcherFunc
		scope  NextActionRequestScope
	)
	if h.matchers != nil {
		if l, s, issues := h.matchers(cfg, st.Meta); len(issues) == 0 && l != nil {
			lookup, scope = gatedNextActionMatchers(l, h.store()), s
			opts = append(opts, nextaction.WithMatchers(lookup))
		}
	}

	eng, err := nextaction.New(cfg, h.userState, h.candidates(st.Meta, lookup, page), opts...)
	if err != nil {
		return nil, nil, false
	}
	return eng, scope, true
}
