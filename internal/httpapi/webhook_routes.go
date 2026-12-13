package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Sourcehaven-BV/rela/internal/acl"
	"github.com/Sourcehaven-BV/rela/internal/dataentryconfig"
	"github.com/Sourcehaven-BV/rela/internal/ingest"
	"github.com/Sourcehaven-BV/rela/internal/principal"
	"github.com/Sourcehaven-BV/rela/internal/readtime"
	"github.com/Sourcehaven-BV/rela/internal/store"
	"github.com/Sourcehaven-BV/rela/internal/visibility"
	"github.com/Sourcehaven-BV/rela/internal/writemode"
)

// DefaultWebhookMaxBodyBytes caps an inbound declarative-webhook body. The
// parsed body becomes an in-memory map that every template interpolation reads,
// so this bounds real memory per concurrent delivery — the action endpoint has
// no such cap, which is precisely the gap this closes.
//
// 1 MiB is generous for the payload shapes this serves (a monitoring alert, a
// form post, an upstream event) while staying small enough that a burst of
// concurrent deliveries cannot exhaust the heap.
const DefaultWebhookMaxBodyBytes int64 = 1 << 20

// webhookMaxAttempts is the conflict-retry budget handed to ingest.Run, set to
// the concurrency webhookMaxInFlight admits (see ingest.Deps.MaxAttempts). A
// caller that does not retry is better served by a fast, honest 409
// than a slow success, and exceeding the budget is reported, never silently
// dropped.
const webhookMaxAttempts = webhookMaxInFlight

// webhookExecTimeout bounds one delivery end to end, so a pathological hook
// cannot pin a request goroutine indefinitely.
const webhookExecTimeout = 30 * time.Second

// errWebhookBusy reports that the in-flight bound was reached. Answered as 503
// with Retry-After rather than 429: the caller did nothing wrong and is not
// rate-limited per se — the server is momentarily saturated, which is what 503
// means. A monitoring producer treats both as retryable, but 503 is the honest
// one.
var errWebhookBusy = errors.New("dataentry: webhook busy")

// webhookResult is the outcome of one delivery, serialized to the caller.
type webhookResult struct {
	Hook     string `json:"hook"`
	Action   string `json:"action"` // created | updated | no_match
	EntityID string `json:"entity_id,omitempty"`
}

// webhookRouter owns the declarative-webhook pipeline. It is a focused type
// rather than a cluster of methods on App for the reason AGENTS.md gives: App
// is at its plimsoll method load line, and seven more handler methods there
// would be seven more things reaching into one struct's fields. This holds the
// three collaborators the pipeline actually needs.
//
// The fields are live accessors, not snapshots, because data-entry.yaml is
// reloadable and the store/manager are swapped on rebind — capturing them at
// construction would pin a stale wiring after a reload.
type webhookRouter struct {
	// state reads the current config+metamodel snapshot.
	state func() *Schema
	// write is the write surface (manager, luaDeps).
	write *writeHandler
	// rawStore is the ungated store, used ONLY for the write-prep body re-read
	// before an append_section step (ingest.Deps.WritePrep). Reads that decide
	// what a delivery acts on go through write.luaDeps().VisibleReader instead.
	rawStore store.Store

	// admit bounds how many deliveries may be in the pipeline at once.
	//
	// This endpoint is unauthenticated BY DESIGN (the fronting proxy owns
	// producer auth), so anyone who can reach the port can reach the write
	// path. Each delivery runs a full type scan and a write, so without a bound
	// a flood turns into unbounded concurrent scans that starve the store for
	// every other caller — the SPA, actions, other nodes. There is no
	// authorization gate to move ahead of that work, so the bound IS the
	// mitigation.
	//
	// Buffered channel rather than a semaphore package: the non-blocking send
	// gives "reject immediately when full" for free, which is what a producer
	// wants — a fast 503 it can retry beats a slow success it has timed out on.
	//
	// Built ONCE per router and shared, like cmdexec's pool. A per-request
	// bound would bound nothing.
	admit chan struct{}
}

// webhookMaxInFlight caps concurrent deliveries across all hooks.
//
// Each delivery scans a whole entity type, so admitting many more than this
// buys contention, not throughput. Small enough that a flood is shed rather
// than absorbed, large enough that a legitimate burst from a monitoring fan-out
// (Icinga dispatches notifications concurrently with no cap of its own) is not
// rejected in normal operation.
const webhookMaxInFlight = 8

// registerDeclarativeWebhookRoutes mounts POST /hooks/{id} for every configured
// webhook. It mounts on the OUTER mux: `inner` only serves `/api/`, and a route
// there would fall through to the SPA catch-all. One pattern per hook is
// resolved from the config snapshot, since ServeMux cannot unregister; a new
// hook needs a restart.
func registerDeclarativeWebhookRoutes(mux *http.ServeMux, hooks *webhookRouter) {
	cfg := hooks.state().Cfg
	if len(cfg.Webhooks) == 0 {
		return
	}
	ids := make([]string, 0, len(cfg.Webhooks))
	for id := range cfg.Webhooks {
		ids = append(ids, id)
	}
	slices.Sort(ids)

	for _, id := range ids {
		hookID := id
		mux.HandleFunc("POST /hooks/"+hookID, func(w http.ResponseWriter, r *http.Request) {
			hooks.handle(w, r, hookID)
		})
	}
}

// handleDeclarativeWebhook runs one delivery through the configured pipeline.
//
// The route is outside /api/, so it binds the hook identity itself and sets
// no-store, since the response names an entity id. For the same reason it
// checks the write mode itself.
//
//archplan:auth=none reason="declarative webhook; the proxy in front authenticates the producer (docs/webhooks.md) and writes are bounded by the hook principal grants in acl.yaml"
func (h *webhookRouter) handle(w http.ResponseWriter, r *http.Request, hookID string) {
	hook, ok := h.state().Cfg.Webhooks[hookID]
	if !ok {
		http.Error(w, "unknown webhook: "+hookID, http.StatusNotFound)
		return
	}

	payload, err := readWebhookPayload(r, hook)
	if err != nil {
		var tooLarge *webhookBodyTooLargeError
		if errors.As(err, &tooLarge) {
			http.Error(w, tooLarge.Error(), http.StatusRequestEntityTooLarge)
			return
		}
		http.Error(w, "invalid request body", http.StatusBadRequest)
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), webhookExecTimeout)
	defer cancel()

	ctx = principal.With(ctx, principal.Webhook(hookID))
	ctx, err = acl.BindRequest(readtime.Ensure(ctx, nowFunc), h.write.acl())
	if err != nil {
		writeWebhookError(w, hookID, err)
		return
	}
	if writemode.From(ctx) != writemode.Live {
		writeModeRefused(w, r.WithContext(ctx), h.write.audit())
		return
	}
	ctx, err = attachBoundReadGate(ctx, h.write.acl())
	if err != nil {
		writeWebhookError(w, hookID, err)
		return
	}

	result, err := h.runPipeline(ctx, hookID, hook, payload)
	if err != nil {
		writeWebhookError(w, hookID, err)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(hook.Respond.StatusOrDefault())
	_ = json.NewEncoder(w).Encode(result)
}

// writeWebhookError maps a pipeline failure onto a status the producer can act
// on. The distinction matters because senders treat the classes differently: a
// 409 says "your delivery was fine, contention lost" and is worth retrying,
// while a 422 says "this payload cannot produce a valid entity" and is not.
func writeWebhookError(w http.ResponseWriter, hookID string, err error) {
	switch {
	case errors.Is(err, errWebhookBusy):
		w.Header().Set("Retry-After", "2")
		slog.Warn("webhook shed load", "hook", hookID, "max_in_flight", webhookMaxInFlight)
		http.Error(w, "server busy, retry shortly", http.StatusServiceUnavailable)
	case errors.Is(err, ingest.ErrConflictExhausted):
		slog.Warn("webhook conflict retries exhausted", "hook", hookID)
		http.Error(w, "conflict: concurrent writes to the same entity", http.StatusConflict)
	case errors.Is(err, context.DeadlineExceeded):
		slog.Warn("webhook timed out", "hook", hookID)
		http.Error(w, "webhook processing timed out", http.StatusGatewayTimeout)
	default:
		slog.Error("webhook failed", "hook", hookID, "error", err)
		http.Error(w, "webhook processing failed", http.StatusInternalServerError)
	}
}

// runPipeline sheds load, then runs the hook's mapping through ingest.Run.
//
// The deps are built per delivery from the router's live accessors: the reader
// and manager are swapped on a config reload.
func (h *webhookRouter) runPipeline(
	ctx context.Context, hookID string, hook dataentryconfig.Webhook, payload webhookPayload,
) (webhookResult, error) {
	if h.admit != nil {
		select {
		case h.admit <- struct{}{}:
			defer func() { <-h.admit }()
		default:
			return webhookResult{}, errWebhookBusy
		}
	}

	deps := h.write.luaDeps()
	res, err := ingest.Run(ctx, ingest.Deps{
		Finder:      visibility.HolderLookupFor(deps.VisibleReader),
		Reader:      deps.VisibleReader,
		World:       deps.World,
		Writer:      h.write.manager,
		WritePrep:   h.rawStore,
		MaxAttempts: webhookMaxAttempts,
		Label:       "webhook:" + hookID,
	}, hook.Mapping(), payload)
	if err != nil {
		return webhookResult{}, err
	}
	return webhookResult{Hook: hookID, Action: res.Action, EntityID: res.EntityID}, nil
}

// --- payload ---------------------------------------------------------------

// webhookBodyTooLargeError reports a body over the hook's cap.
type webhookBodyTooLargeError struct{ limit int64 }

func (e *webhookBodyTooLargeError) Error() string {
	return "request body exceeds " + strconv.FormatInt(e.limit, 10) + " bytes"
}

// webhookPayload is the interpolation scope for one delivery: the parsed body,
// the query string, and the ALLOWLISTED headers.
type webhookPayload struct {
	body    map[string]any
	query   url.Values
	headers map[string]string
	// markdown holds the hook's markdown: references.
	markdown map[string]bool
	now      time.Time
}

// readWebhookPayload reads and parses the request within the hook's body cap.
//
// The cap is enforced with an io.LimitReader at limit+1 bytes so an oversized
// body is DETECTED rather than silently truncated — a truncated JSON body would
// usually fail to parse, but a truncated form body parses fine and would write
// a quietly-wrong entity.
func readWebhookPayload(r *http.Request, hook dataentryconfig.Webhook) (webhookPayload, error) {
	limit := hook.MaxBodyBytes
	if limit <= 0 {
		limit = DefaultWebhookMaxBodyBytes
	}

	raw, err := io.ReadAll(io.LimitReader(r.Body, limit+1))
	if err != nil {
		return webhookPayload{}, fmt.Errorf("read body: %w", err)
	}
	if int64(len(raw)) > limit {
		return webhookPayload{}, &webhookBodyTooLargeError{limit: limit}
	}

	p := webhookPayload{
		body:     map[string]any{},
		query:    r.URL.Query(),
		headers:  extractAllowedHeaders(r, hook.Headers),
		markdown: markdownRefs(hook.Markdown),
		now:      time.Now().UTC(),
	}

	contentType := r.Header.Get("Content-Type")
	mediaType, _, _ := strings.Cut(contentType, ";")
	switch strings.TrimSpace(strings.ToLower(mediaType)) {
	case "application/x-www-form-urlencoded":
		values, parseErr := url.ParseQuery(string(raw))
		if parseErr != nil {
			return webhookPayload{}, fmt.Errorf("parse form body: %w", parseErr)
		}
		for k := range values {
			p.body[k] = values.Get(k)
		}
	default:
		if len(raw) > 0 {
			if err := json.Unmarshal(raw, &p.body); err != nil {
				return webhookPayload{}, fmt.Errorf("parse json body: %w", err)
			}
		}
	}
	return p, nil
}

// extractAllowedHeaders projects ONLY the allowlisted headers.
//
// An allowlist, never pass-through: request headers carry session cookies,
// bearer tokens and proxy-injected identity assertions, and a template that
// could reach any header would let a hook persist one into entity content —
// where it is then served back on every read. The config validator additionally
// refuses the always-wrong names outright.
func extractAllowedHeaders(r *http.Request, allowed []string) map[string]string {
	if len(allowed) == 0 {
		return map[string]string{}
	}
	out := make(map[string]string, len(allowed))
	for _, name := range allowed {
		if v := r.Header.Get(name); v != "" {
			out[strings.ToLower(name)] = v
		}
	}
	return out
}

// DefaultMatchRef implements ingest.Source: a find.match property with no
// find.values entry reads the body field of the same name.
func (p webhookPayload) DefaultMatchRef(prop string) string {
	return "body." + prop
}

// Kind implements ingest.Source. A reference the hook lists under markdown:
// is markdown, which keeps its line breaks in create_if_missing.content.
// Every other value is raw: the producer is authenticated by the fronting
// proxy and may send markdown on purpose, flattened to one line.
func (p webhookPayload) Kind(ref string) ingest.ValueKind {
	if p.markdown[ref] {
		return ingest.ValueMarkdown
	}
	return ingest.ValueRaw
}

// SanitizeBody implements ingest.Source. Any caller of the hook chooses its
// values, so every body it fills is sanitized after interpolation.
func (webhookPayload) SanitizeBody() bool { return true }

// markdownRefs turns a hook's markdown: list into a set.
func markdownRefs(refs []string) map[string]bool {
	out := make(map[string]bool, len(refs))
	for _, ref := range refs {
		out[ref] = true
	}
	return out
}

// Resolve implements ingest.Source: it looks up one {{...}} reference, returning
// "" when absent. It supports {{body.<path>}}, {{query.<name>}},
// {{header.<name>}} (allowlisted headers only), {{now}} and {{today}}.
// It returns the RAW producer value, which is not safe to write into a document.
// Only ingest.Interpolate may call it: that is where each value is flattened so
// a payload cannot forge markdown structure.
func (p webhookPayload) Resolve(ref string) string {
	switch ref {
	case "now":
		return p.now.Format(time.RFC3339)
	case "today":
		return p.now.Format("2006-01-02")
	}
	namespace, path, ok := strings.Cut(ref, ".")
	if !ok {
		return ""
	}
	switch namespace {
	case "body":
		return stringifyWebhookValue(lookupPath(p.body, path))
	case "query":
		return p.query.Get(path)
	case "header":
		return p.headers[strings.ToLower(path)]
	default:
		return ""
	}
}

// lookupPath walks a dotted path into a decoded JSON object.
func lookupPath(root map[string]any, path string) any {
	var current any = root
	for segment := range strings.SplitSeq(path, ".") {
		obj, ok := current.(map[string]any)
		if !ok {
			return nil
		}
		current, ok = obj[segment]
		if !ok {
			return nil
		}
	}
	return current
}

// stringifyWebhookValue renders a decoded JSON value for substitution.
//
// Numbers are formatted without a trailing ".0" because encoding/json decodes
// every number as float64: a plain %v would turn an alert's `attempt: 3` into
// "3" but `port: 8080` into "8080" and `1e+06` for a large one, so the integral
// case is normalized explicitly.
func stringifyWebhookValue(v any) string {
	switch t := v.(type) {
	case nil:
		return ""
	case string:
		return t
	case bool:
		return strconv.FormatBool(t)
	case float64:
		if t == float64(int64(t)) {
			return strconv.FormatInt(int64(t), 10)
		}
		return strconv.FormatFloat(t, 'f', -1, 64)
	default:
		encoded, err := json.Marshal(t)
		if err != nil {
			return ""
		}
		return string(encoded)
	}
}
