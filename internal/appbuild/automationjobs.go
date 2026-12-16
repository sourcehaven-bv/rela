package appbuild

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"iter"
	"log/slog"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Sourcehaven-BV/rela/internal/audit"
	"github.com/Sourcehaven-BV/rela/internal/autocascade"
	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/flowcfg/triggers"
	"github.com/Sourcehaven-BV/rela/internal/jobs"
	"github.com/Sourcehaven-BV/rela/internal/lua"
	"github.com/Sourcehaven-BV/rela/internal/metamodel"
	"github.com/Sourcehaven-BV/rela/internal/principal"
	"github.com/Sourcehaven-BV/rela/internal/state"
	"github.com/Sourcehaven-BV/rela/internal/store"
	"github.com/Sourcehaven-BV/rela/internal/visibility"
)

// automationJobKind runs one `background: true` automation action
// (TKT-2Q4UFI).
var automationJobKind = jobs.NewKind("automation", "run-lua")

const (
	// maxAutomationJobHops bounds a chain of background jobs whose writes
	// trigger further background jobs (A → B → A). Every job starts a new
	// cascade, so the cascade's own MaxDepth does not bound it.
	maxAutomationJobHops = 8

	// maxAutomationJobRuns bounds the reruns one job makes for saves that
	// arrive while it runs.
	maxAutomationJobRuns = 5
)

// automationJobs schedules and runs background automation actions.
//
// # Delivery
//
// With a queue (rela-server, desktop) a trigger enqueues a job, and the
// queue's idempotency key coalesces the saves made while it is pending.
// Without one (every other assembly, such as a CLI command) the action runs
// in the foreground right after the cascade, once per save: a one-shot
// process would exit before its queue ran the job.
//
// # Saves during a run
//
// The idempotency key also collapses against a RUNNING job, and against one
// that has returned but whose completion the queue has not recorded yet. So
// each trigger writes a fresh token to state.KV before it enqueues, a run
// repeats while the token it started with has changed, and a run records the
// token it handled. A trigger whose enqueue collapsed retries the enqueue a
// few times until a run has handled its token or a new job is queued. On
// postgres the KV is shared, so a token written by another node is seen too.
//
// # Authority
//
// The payload only selects a configured action. Identity, capabilities and
// the script come from the live flows.yaml rules, so a stale or redelivered job
// cannot run anything the configuration no longer declares. Every run starts
// from a fresh context: nothing of the saver's request reaches the job except
// the saver's name and the proposal the save came from, which the audit log
// records as data.
type automationJobs struct {
	rules []triggers.Rule
	kv    state.KV
	raw   rawEntityLister
	queue jobs.Client // nil: foreground delivery

	locksMu sync.Mutex
	locks   map[string]*keyLock

	// tokenMu serializes recordTrigger's read and write of a token. It is
	// process-local: two nodes writing one key can still lose a hop count.
	tokenMu sync.Mutex

	// followUpDelay spaces the enqueue retries after a collapsed enqueue.
	followUpDelay time.Duration

	// deleted holds the keys of the sealed last states that queued
	// `on.deleted` jobs carry.
	deleted *deletedStates

	// gateDeleted shows an `on.deleted` job the deleted state as the job's
	// reader may: [visibility.GateDeleted], replaced only in tests.
	gateDeleted func(ctx context.Context, reader any, last *entity.Entity) (*entity.Entity, bool)

	// runner and engine are set by bind once the services exist: the
	// handler needs the scheduled Lua deps, which are built after the entity
	// manager that triggers it.
	runner automationJobRunner
	engine *triggers.Engine
}

// automationJobRunner is what a job needs from the assembled services.
type automationJobRunner interface {
	ScheduledLuaWriteDeps() lua.WriteDeps
	ExecuteFile(ctx context.Context, path string, deps lua.WriteDeps, e *entity.Entity) error
	// BindIdentity attaches one ACL request for the ctx principal, so the
	// job's reads, writes and transition guards all decide as that identity.
	BindIdentity(ctx context.Context) (context.Context, error)
}

// rawEntityLister reads every face of a renamed entity unredacted, the way
// a save's cascade sees it when it evaluates triggers.
type rawEntityLister interface {
	ListEntities(ctx context.Context, q store.EntityQuery) iter.Seq2[*entity.Entity, error]
}

type keyLock struct {
	mu   sync.Mutex
	refs int
}

const (
	followUpAttempts     = 5
	defaultFollowUpDelay = 500 * time.Millisecond
)

func newAutomationJobs(
	rules []triggers.Rule, kv state.KV, raw rawEntityLister, queue jobs.Client,
) (*automationJobs, error) {
	if kv == nil || raw == nil {
		return nil, errors.New("appbuild: automation jobs need a state store and a store")
	}
	return &automationJobs{
		rules: rules, kv: kv, raw: raw, queue: queue,
		locks: map[string]*keyLock{}, followUpDelay: defaultFollowUpDelay,
		deleted: &deletedStates{kv: kv}, gateDeleted: visibility.GateDeleted,
	}, nil
}

// bind connects the runner and, in queue mode, registers the job kind.
// A registration failure fails assembly: without the handler every
// matching save would be refused at enqueue.
func (a *automationJobs) bind(r automationJobRunner, engine *triggers.Engine) error {
	a.runner = r
	a.engine = engine
	if a.queue == nil || !hasBackgroundActions(a.rules) {
		return nil
	}
	if err := a.queue.Register(automationJobKind, a.handle); err != nil {
		return fmt.Errorf("appbuild: register automation jobs: %w", err)
	}
	return nil
}

// automationJobPayload is the job's payload. Every field selects or
// records; none grants.
type automationJobPayload struct {
	Automation string
	LuaFile    string
	ID         string
	Face       entity.Face
	Hops       int
	// By is the user whose save triggered the job, for the audit label.
	By string
	// Proposal is the accepted changeset that save came from, for the record
	// only; zero for a direct save. A queued run may handle a later save than
	// the one that queued it ([proposalOfRun]).
	Proposal audit.Proposal
	// Last is the raw final state of the face an `on.deleted` trigger fired
	// for (TKT-Q0AQ840); nil for every other trigger. The face is gone, so
	// the job cannot read it from the store. Like the other fields it grants
	// nothing: the job shows it to the script only as far as the job's own
	// identity may read it (see runOnce).
	//
	// It never enters the job table as it is. A queued job carries it as
	// Sealed, readable only with the key Handle names (see deletedStates).
	Last *entity.Entity
	// Handle names the key of Sealed in deletedStates; empty unless the job
	// is a queued `on.deleted` job.
	Handle string
	// Sealed is Last, encrypted under the key Handle names.
	Sealed string
}

// deleted reports whether p is an `on.deleted` job.
func (p automationJobPayload) deleted() bool { return p.Last != nil || p.Handle != "" }

func (p automationJobPayload) key() string {
	k := fmt.Sprintf("automation:%s:%s:%s", p.Automation, p.LuaFile, entity.FormatStateRef(p.ID, p.Face))
	if p.deleted() {
		k += ":deleted"
	}
	return k
}

// toMap is the payload the queue stores. Last is left out: enqueue seals it
// into Handle and Sealed first.
func (p automationJobPayload) toMap() map[string]any {
	m := map[string]any{
		"automation": p.Automation, "lua_file": p.LuaFile,
		"id": p.ID, "face": string(p.Face), "hops": p.Hops, "by": p.By,
	}
	if s := encodeProposal(p.Proposal); s != "" {
		m["proposal"] = s
	}
	if p.Handle != "" {
		m["handle"], m["sealed"] = p.Handle, p.Sealed
	}
	return m
}

func payloadFromMap(m map[string]any) (automationJobPayload, error) {
	str := func(k string) string { v, _ := m[k].(string); return v }
	p := automationJobPayload{
		Automation: str("automation"), LuaFile: str("lua_file"),
		ID: str("id"), Face: entity.Face(str("face")), By: str("by"),
		Handle: str("handle"), Sealed: str("sealed"), Proposal: decodeProposal(str("proposal")),
	}
	// A JSON round-trip turns the int into a float64.
	switch h := m["hops"].(type) {
	case int:
		p.Hops = h
	case float64:
		p.Hops = int(h)
	}
	if p.Automation == "" || p.LuaFile == "" || p.ID == "" {
		return p, errors.New("automation job: incomplete payload")
	}
	if (p.Handle == "") != (p.Sealed == "") {
		return p, errors.New("automation job: incomplete deleted state")
	}
	return p, nil
}

// runningJobsKey marks a ctx as running the jobs with those keys, so their
// own writes, and the writes of jobs they trigger, do not schedule them
// again. The value is a []string, copied on every addition.
type runningJobsKey struct{}

// jobHopsKey carries the hop count of the running job into the triggers its
// writes cause.
type jobHopsKey struct{}

func runningJobs(ctx context.Context) []string {
	keys, _ := ctx.Value(runningJobsKey{}).([]string)
	return keys
}

// jobContext is the context a job starts from: base, plus the loop guards
// carried over from the ctx that triggered it, and nothing else.
func jobContext(base, from context.Context) context.Context {
	if keys := runningJobs(from); keys != nil {
		base = context.WithValue(base, runningJobsKey{}, keys)
	}
	if hops, ok := from.Value(jobHopsKey{}).(int); ok {
		base = context.WithValue(base, jobHopsKey{}, hops)
	}
	return base
}

// EnqueueScript implements autocascade.BackgroundScripts.
func (a *automationJobs) EnqueueScript(ctx context.Context, s autocascade.BackgroundScript) error {
	return a.schedule(ctx, automationJobPayload{
		Automation: s.Automation, LuaFile: s.LuaFile, ID: s.Ref.ID, Face: s.Ref.Face,
		By: principal.From(ctx).User,
	})
}

// schedule enqueues the job p names, or runs it in the foreground when there
// is no queue.
func (a *automationJobs) schedule(ctx context.Context, p automationJobPayload) error {
	if slices.Contains(runningJobs(ctx), p.key()) {
		return nil // a write by this job, or by a job it triggered
	}
	hops, _ := ctx.Value(jobHopsKey{}).(int)
	p.Hops = hops + 1
	p.Proposal = jobProposal(ctx)
	if p.Hops > maxAutomationJobHops {
		return fmt.Errorf("automation %q: background jobs triggered each other %d times; not scheduling %s again",
			p.Automation, maxAutomationJobHops, p.LuaFile)
	}
	act, ok := findBackgroundAction(a.rules, p.Automation, p.LuaFile)
	if !ok {
		return fmt.Errorf("automation %q: no background action for %s", p.Automation, p.LuaFile)
	}
	slog.Debug("automation background action triggered", "automation", p.Automation,
		"lua_file", p.LuaFile, "entity", p.ID, "by", p.By)
	if a.queue == nil {
		return a.runForeground(ctx, p)
	}
	if p.Last != nil {
		// Each delete is its own event with its own last state, so it is
		// never collapsed into another job and needs no trigger token.
		return a.enqueue(ctx, p, act)
	}
	token, err := a.recordTrigger(ctx, p.key(), p.Hops, p.Proposal.Changeset)
	if err != nil {
		return fmt.Errorf("automation %q: record trigger: %w", p.Automation, err)
	}
	err = a.enqueue(ctx, p, act)
	if errors.Is(err, jobs.ErrDuplicateJob) {
		// The follow-up outlives the save, and the save's ctx may carry a
		// transaction's job deferral that is flushed by then.
		go a.followUp(p, act, string(token)) //nolint:gosec,contextcheck // see above
		return nil
	}
	return err
}

func (a *automationJobs) enqueue(ctx context.Context, p automationJobPayload, act triggers.Action) error {
	key := p.key()
	if p.Last != nil {
		key = "" // see schedule
		handle, sealed, err := a.deleted.seal(ctx, p.Last)
		if err != nil {
			return err
		}
		p.Handle, p.Sealed = handle, sealed
	}
	err := a.queue.Enqueue(ctx, jobs.Job{
		Kind:           automationJobKind,
		Payload:        p.toMap(),
		Retry:          jobRetry(act.Retry),
		IdempotencyKey: key,
	})
	if err != nil && p.Handle != "" {
		// No job holds the sealed state, so its key goes too.
		if eErr := a.deleted.erase(ctx, p.ID, p.Handle); eErr != nil {
			slog.Warn("automation job: deleted-state key not erased", "entity", p.ID, "error", eErr)
		}
	}
	return err
}

// runForeground runs the job now, on a fresh context. The saver learns only
// that the action failed; the script's error, which may name what the job's
// identity can read, goes to the log.
func (a *automationJobs) runForeground(ctx context.Context, p automationJobPayload) error {
	if err := a.run(jobContext(context.Background(), ctx), p); err != nil {
		slog.Warn("automation background action failed",
			"automation", p.Automation, "lua_file", p.LuaFile, "entity", p.ID, "error", err)
		return fmt.Errorf("automation %q: background action failed", p.Automation)
	}
	return nil
}

// followUp covers a save whose enqueue collapsed into a job that may already
// have made its last token check. It re-enqueues until a run has handled
// the token, a later save has taken over, or a new job is queued. A job
// that is still pending or running sees the token itself.
func (a *automationJobs) followUp(p automationJobPayload, act triggers.Action, token string) {
	ctx := context.Background()
	key := p.key()
	for i := range followUpAttempts {
		time.Sleep(a.followUpDelay * time.Duration(i+1))
		current, readErr := a.token(ctx, key)
		if readErr != nil || current != token {
			return // unreadable, or a later save follows up
		}
		if handled, hErr := a.handled(ctx, key); hErr != nil || handled == token {
			return
		}
		err := a.enqueue(ctx, p, act)
		if !errors.Is(err, jobs.ErrDuplicateJob) {
			if err != nil {
				slog.Warn("automation background action not scheduled",
					"automation", p.Automation, "entity", p.ID, "error", err)
			}
			return
		}
	}
}

// EntityRenamed schedules, for the new id, the background actions whose
// triggers match the renamed entity: a pending job names the old id and
// would find nothing. It reads every face raw, as a save's cascade does, so
// the trigger decides on the same values whoever renamed it. A failure is
// logged here and never returned: the rename stands, and the hook that
// calls this reports its errors as alias-rewrite failures.
func (a *automationJobs) EntityRenamed(ctx context.Context, _, newID string) error {
	if a.engine == nil || !hasBackgroundActions(a.rules) {
		return nil
	}
	q := store.EntityQuery{IDs: []string{newID}, Faces: store.AllFaces()}
	for e, err := range a.raw.ListEntities(ctx, q) {
		if err != nil {
			slog.Warn("automation background actions not scheduled after rename", "entity", newID, "error", err)
			return nil
		}
		res := a.engine.Process(ctx, triggers.Event{Type: triggers.EventEntityRenamed, Entity: e})
		for _, l := range res.LuaToExecute {
			if !l.Background {
				continue
			}
			err := a.EnqueueScript(ctx, autocascade.BackgroundScript{
				Automation: l.AutomationName, LuaFile: l.FilePath, Ref: e.Ref(),
			})
			if err != nil {
				slog.Warn("automation background action failed after rename",
					"automation", l.AutomationName, "entity", newID, "error", err)
			}
		}
	}
	return nil
}

// EntityStateDeleted implements entitymanager.DeleteNotifier: it schedules
// the background actions whose `on.deleted` trigger matches the deleted face,
// carrying its last state (TKT-Q0AQ840). The engine decides on the raw state,
// as a save's cascade does, so the trigger fires the same whoever deleted it.
func (a *automationJobs) EntityStateDeleted(ctx context.Context, last *entity.Entity) error {
	if a.engine == nil || last == nil || !HasDeletedTriggers(a.rules) {
		return nil
	}
	res := a.engine.Process(ctx, triggers.Event{Type: triggers.EventEntityDeleted, Entity: last})
	var errs []error
	for _, l := range res.LuaToExecute {
		if !l.Background {
			continue // unreachable: load validation refuses them under `on.deleted`
		}
		err := a.schedule(ctx, automationJobPayload{
			Automation: l.AutomationName, LuaFile: l.FilePath, ID: last.ID, Face: last.Face,
			By: principal.From(ctx).User, Last: last.Clone(),
		})
		if err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// EntityDeleted implements entitymanager.AliasRewriter; a job for a deleted
// entity finds nothing and ends.
func (a *automationJobs) EntityDeleted(context.Context, string) error { return nil }

// EntityFaceDeleted implements entitymanager.AliasRewriter.
func (a *automationJobs) EntityFaceDeleted(context.Context, string, entity.Face) error { return nil }

// EntityPurged implements entitymanager.PurgeNotifier: it erases the sealed
// last states that pending `on.deleted` jobs hold for id, so those jobs end
// without reading them.
func (a *automationJobs) EntityPurged(ctx context.Context, id string) error {
	return a.deleted.purge(ctx, id, HasDeletedTriggers(a.rules))
}

// handle is the queue handler. The queue's ctx carries no request.
func (a *automationJobs) handle(ctx context.Context, j jobs.Job) error {
	p, err := payloadFromMap(j.Payload)
	if err != nil {
		slog.Warn("automation job dropped", "error", err)
		return nil
	}
	if p.Handle == "" {
		return a.run(ctx, p)
	}
	return a.handleDeleted(ctx, j, p)
}

// handleDeleted opens the sealed state of an `on.deleted` job, runs the job
// on it, and erases its key once no delivery will follow: after a success,
// a drop, or a failure on the final attempt. A failure the queue retries
// keeps the key for the retry.
func (a *automationJobs) handleDeleted(ctx context.Context, j jobs.Job, p automationJobPayload) error {
	last, err := a.deleted.open(ctx, p.ID, p.Face, p.Handle, p.Sealed)
	switch {
	case errors.Is(err, errDeletedStateErased), errors.Is(err, errDeletedStateCorrupt):
		// The key may outlive a purge that only changed the generation.
		a.eraseDeleted(ctx, p)
		slog.Info("automation job dropped", "automation", p.Automation, "entity", p.ID, "reason", err)
		return nil
	case err != nil && !j.FinalAttempt():
		return err
	case err != nil:
		a.eraseDeleted(ctx, p)
		return err
	}
	// The AAD already binds id and face; this check is defense in depth.
	if last.ID != p.ID || last.Face != p.Face {
		a.eraseDeleted(ctx, p)
		slog.Warn("automation job dropped: deleted state names another face",
			"automation", p.Automation, "entity", p.ID)
		return nil
	}
	p.Last = last
	runErr := a.run(ctx, p)
	if runErr == nil || j.FinalAttempt() {
		a.eraseDeleted(ctx, p)
	}
	return runErr
}

// eraseDeleted erases p's key. A failure is logged: the job's outcome
// stands, and the queue's retention sweep still removes the sealed state.
//
// It runs on a context of its own: the job's may have ended with its
// timeout, which is one way a final attempt fails.
func (a *automationJobs) eraseDeleted(ctx context.Context, p automationJobPayload) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), time.Minute)
	defer cancel()
	if err := a.deleted.erase(ctx, p.ID, p.Handle); err != nil {
		slog.Warn("automation job: deleted-state key not erased",
			"automation", p.Automation, "entity", p.ID, "error", err)
	}
}

// run executes the action. In queue mode it repeats while saves arrive
// during the run. A configuration problem ends the job without an error,
// since a retry would meet it again; a script error is returned, so the
// queue retries.
func (a *automationJobs) run(ctx context.Context, p automationJobPayload) error {
	if a.runner == nil {
		return errors.New("automation job: services not bound")
	}
	act, ok := findBackgroundAction(a.rules, p.Automation, p.LuaFile)
	if !ok {
		slog.Warn("automation job dropped: the action is no longer configured",
			"automation", p.Automation, "lua_file", p.LuaFile, "entity", p.ID)
		return nil
	}
	key := p.key()
	if a.queue != nil {
		// Foreground runs need no lock: each save runs its own job on its
		// own goroutine, and a nested run of the same key is suppressed.
		defer a.lock(key)()
	}

	user := act.RunAs
	if user == "" {
		user = principal.UserAutomation
	}
	label := "automation-job:" + p.Automation
	if p.By != "" {
		label += ";by=" + p.By
	}
	ctx = principal.With(ctx, principal.Principal{User: user, Tool: principal.ToolAutomationJob})
	ctx = audit.WithTriggeredBy(ctx, label)
	ctx = audit.WithProposal(ctx, p.Proposal)
	ctx = context.WithValue(ctx, runningJobsKey{}, append(slices.Clone(runningJobs(ctx)), key))
	// Queue mode overrides this per run with the hop count of the trigger
	// it handles; a foreground run handles only its own trigger.
	ctx = context.WithValue(ctx, jobHopsKey{}, p.Hops)
	ctx, err := a.runner.BindIdentity(ctx)
	if err != nil {
		return fmt.Errorf("automation %q: identity %q: %w", p.Automation, user, err)
	}

	if a.queue == nil || p.deleted() {
		return a.runOnce(ctx, p, act, user)
	}
	for range maxAutomationJobRuns {
		before, err := a.token(ctx, key)
		if err != nil {
			return err
		}
		handled, err := a.handled(ctx, key)
		if err != nil {
			return err
		}
		if before != "" && handled == before {
			return nil // an earlier run handled this save
		}
		// A save that collapsed into this job may sit further along a
		// chain than the save that queued it. Run with its hop count, or
		// jobs that trigger each other while running would reset the
		// count and outlast maxAutomationJobHops (BUG-WKL0M2).
		p.Hops = max(p.Hops, tokenHops(before))
		runCtx := context.WithValue(ctx, jobHopsKey{}, p.Hops)
		runCtx = audit.WithProposal(runCtx, proposalOfRun(p.Proposal, before))
		if runErr := a.runOnce(runCtx, p, act, user); runErr != nil {
			return runErr
		}
		if err = a.kv.Put(ctx, handledKey(key), []byte(before)); err != nil {
			return fmt.Errorf("automation job: record handled trigger: %w", err)
		}
		after, err := a.token(ctx, key)
		if err != nil {
			return err
		}
		if after == before {
			return nil
		}
	}
	// Returning an error lets the retry policy run the job again for the
	// save it has not handled.
	return fmt.Errorf("automation %q: entity %s kept changing; stopped after %d runs",
		p.Automation, p.ID, maxAutomationJobRuns)
}

// runOnce reads the entity as the job's identity and runs the script on it.
func (a *automationJobs) runOnce(
	ctx context.Context, p automationJobPayload, act triggers.Action, user string,
) error {
	deps := a.runner.ScheduledLuaWriteDeps()
	http, ai, mail, writeFile, secrets, tokens := act.Capabilities.Fields()
	deps.Capabilities = lua.Capabilities{
		HTTP: http, AI: ai, Mail: mail, WriteFile: writeFile, Secrets: secrets, Tokens: tokens,
	}
	e, err := a.subject(ctx, deps.VisibleReader, p)
	if err != nil {
		slog.Warn("automation job dropped: entity not readable by this identity, missing, or restored",
			"automation", p.Automation, "entity", p.ID, "principal", user, "error", err)
		return nil
	}
	if err := a.runner.ExecuteFile(ctx, p.LuaFile, deps, e); err != nil {
		return fmt.Errorf("automation %q: %s: %w", p.Automation, p.LuaFile, err)
	}
	return nil
}

// errDeletedHidden reports a deleted face the job's identity may not read.
var errDeletedHidden = errors.New("the deleted entity is not readable by this identity")

// errDeletedLive reports a deleted face that is stored again: restored
// after a soft delete, or recreated under the same id.
var errDeletedLive = errors.New("the deleted entity exists again")

// jsonNumbers turns each json.Number in v into an int when it is whole and
// a float64 otherwise, so a deleted state reaches the script with the
// number types a live read gives it.
func jsonNumbers(v any) any {
	switch t := v.(type) {
	case json.Number:
		if i, err := t.Int64(); err == nil {
			return int(i)
		}
		if f, err := t.Float64(); err == nil {
			return f
		}
		return t.String()
	case map[string]any:
		for k, e := range t {
			t[k] = jsonNumbers(e)
		}
		return t
	case []any:
		for i := range t {
			t[i] = jsonNumbers(t[i])
		}
		return t
	default:
		return v
	}
}

// subject is the entity the script receives: the stored face read as the
// job's identity, or for an `on.deleted` job the face's last state, gated
// the same way.
func (a *automationJobs) subject(
	ctx context.Context, reader lua.EntityReader, p automationJobPayload,
) (*entity.Entity, error) {
	if p.Last == nil {
		return reader.GetAddress(ctx, entity.FormatStateRef(p.ID, p.Face))
	}
	// A live row at the ref means the delete was undone or the id reused.
	// The job then has nothing to report, and the gate would decide on the
	// new row's grants instead of the deleted one's. The check runs on both
	// sides of the gate, so a row that appears while the gate runs is seen.
	if err := a.noLiveRow(ctx, p); err != nil {
		return nil, err
	}
	e, ok := a.gateDeleted(ctx, reader, p.Last)
	if !ok {
		return nil, errDeletedHidden
	}
	if err := a.noLiveRow(ctx, p); err != nil {
		return nil, err
	}
	return e, nil
}

// noLiveRow returns errDeletedLive when the payload's face is stored and not
// soft-deleted, or the read error.
func (a *automationJobs) noLiveRow(ctx context.Context, p automationJobPayload) error {
	q := store.EntityQuery{IDs: []string{p.ID}, Faces: store.AllFaces()}
	for e, err := range a.raw.ListEntities(ctx, q) {
		if err != nil {
			return err
		}
		if e.Face == p.Face {
			return errDeletedLive
		}
	}
	return nil
}

// lock takes the per-key lock and returns its release. An entry lives only
// while someone holds or waits for it.
func (a *automationJobs) lock(key string) func() {
	a.locksMu.Lock()
	l, ok := a.locks[key]
	if !ok {
		l = &keyLock{}
		a.locks[key] = l
	}
	l.refs++
	a.locksMu.Unlock()
	l.mu.Lock()
	return func() {
		l.mu.Unlock()
		a.locksMu.Lock()
		l.refs--
		if l.refs == 0 {
			delete(a.locks, key)
		}
		a.locksMu.Unlock()
	}
}

func (a *automationJobs) handled(ctx context.Context, key string) (string, error) {
	return a.read(ctx, handledKey(key))
}

func (a *automationJobs) token(ctx context.Context, key string) (string, error) {
	return a.read(ctx, tokenKey(key))
}

func (a *automationJobs) read(ctx context.Context, k string) (string, error) {
	b, err := a.kv.Get(ctx, k)
	if err != nil {
		if os.IsNotExist(err) || errors.Is(err, fs.ErrNotExist) {
			return "", nil
		}
		return "", fmt.Errorf("automation job: read %s: %w", k, err)
	}
	return string(b), nil
}

// tokenKey hashes the job key, which holds operator- and user-chosen text,
// into a fixed-shape state key.
func tokenKey(jobKey string) string {
	sum := sha256.Sum256([]byte(jobKey))
	return "automation-jobs/" + hex.EncodeToString(sum[:])
}

// handledKey records the token of the last save a run handled.
func handledKey(jobKey string) string { return tokenKey(jobKey) + "-handled" }

// recordTrigger writes a new token for key and returns it. While the current
// token is unhandled, the new one keeps the higher hop count: otherwise an
// unrelated save between two reruns would lower a chain's count
// (BUG-WKL0M2). A fresh save may therefore inherit a chain's count, which
// errs toward stopping early.
func (a *automationJobs) recordTrigger(
	ctx context.Context, key string, hops int, changeset string,
) ([]byte, error) {
	a.tokenMu.Lock()
	defer a.tokenMu.Unlock()
	current, err := a.token(ctx, key)
	if err != nil {
		return nil, err
	}
	if current != "" {
		handled, hErr := a.handled(ctx, key)
		if hErr != nil {
			return nil, hErr
		}
		if handled != current {
			hops = max(hops, tokenHops(current))
		}
	}
	token := newToken(hops, changeset)
	if err := a.kv.Put(ctx, tokenKey(key), token); err != nil {
		return nil, err
	}
	return token, nil
}

// newToken returns a fresh trigger token with the trigger's hop count and
// changeset, which [tokenHops] and [tokenChangeset] read back.
func newToken(hops int, changeset string) []byte {
	b := make([]byte, 16)
	_, _ = rand.Read(b) // never fails (crypto/rand)
	return formatToken(hex.EncodeToString(b), changeset, hops)
}

// tokenHops returns the hop count in a token from [newToken]. A token
// without one, written before tokens carried it, reads as 0, so the job's
// own payload count applies.
func tokenHops(token string) int {
	_, hops, ok := strings.Cut(token, "/")
	if !ok {
		return 0
	}
	n, err := strconv.Atoi(hops)
	if err != nil {
		return 0
	}
	return n
}

func jobRetry(r metamodel.JobRetry) jobs.Retry {
	switch r {
	case metamodel.JobRetryNever:
		return jobs.RetryNever
	case metamodel.JobRetryPersistent:
		return jobs.RetryPersistent
	default:
		return jobs.RetryBounded
	}
}

// findBackgroundAction resolves a job to its configured action. Load
// validation makes (automation name, lua_file) unique among background
// actions, so at most one matches.
func findBackgroundAction(rules []triggers.Rule, name, file string) (triggers.Action, bool) {
	for _, auto := range rules {
		if auto.Name != name {
			continue
		}
		for _, act := range auto.Do {
			if act.Background && act.LuaFile == file {
				return act, true
			}
		}
	}
	return triggers.Action{}, false
}

// HasDeletedTriggers reports whether a rule in rules fires on `on.deleted`.
func HasDeletedTriggers(rules []triggers.Rule) bool {
	for _, auto := range rules {
		if auto.On.Deleted {
			return true
		}
	}
	return false
}

func hasBackgroundActions(rules []triggers.Rule) bool {
	for _, auto := range rules {
		for _, act := range auto.Do {
			if act.Background {
				return true
			}
		}
	}
	return false
}

// servicesJobRunner adapts the assembled services to automationJobRunner,
// keeping the two methods off Services, which is at its plimsoll cap.
type servicesJobRunner struct{ s *Services }

func (r servicesJobRunner) ScheduledLuaWriteDeps() lua.WriteDeps {
	return r.s.Scheduler().ScheduledLuaWriteDeps()
}

func (r servicesJobRunner) BindIdentity(ctx context.Context) (context.Context, error) {
	return identityBinderFor(r.s.aclDeclarative, servicesClock(r.s))(ctx)
}

func (r servicesJobRunner) ExecuteFile(ctx context.Context, path string, deps lua.WriteDeps, e *entity.Entity) error {
	return r.s.scriptEngine.ExecuteFile(ctx, path, deps, e, nil)
}
