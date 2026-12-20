package appbuild

import (
	"context"
	"errors"
	"sync/atomic"
	"time"

	"github.com/Sourcehaven-BV/rela/internal/entitymanager"
	"github.com/Sourcehaven-BV/rela/internal/flowrun"
	"github.com/Sourcehaven-BV/rela/internal/flowrun/sqlflowrun"
	"github.com/Sourcehaven-BV/rela/internal/jobs"
	"github.com/Sourcehaven-BV/rela/internal/principal"
	"github.com/Sourcehaven-BV/rela/internal/proposals"
	"github.com/Sourcehaven-BV/rela/internal/proposer"
	"github.com/Sourcehaven-BV/rela/internal/realtime"
	"github.com/Sourcehaven-BV/rela/internal/store"
)

// FlowControlOver is [FlowControlFor] with its reads going to st, which
// wraps s's store. Test-only: it lets a budget test count the store reads
// a flow call makes.
func FlowControlOver(s *Services, st store.Store) *FlowControl {
	reader, _, holders := scriptReads(st, s.aclDeclarative, s.fieldReads, s.worlds, historySchema(s.meta))
	return &FlowControl{
		eng: s.flowEngine, d: s.aclDeclarative, rows: reader, holders: holders, raw: st, meta: s.meta,
		writer: entitymanager.FieldGated(s.entityManager), now: time.Now,
	}
}

// HasVersionSweep reports whether s assembled a version-reconciliation sweep.
// Test-only: it lets the external tests check the wiring through New without
// widening Services.
func HasVersionSweep(s *Services) bool { return s.versionSweep != nil }

// PromoterFor returns the promoter assembly wires into s's channel service,
// and whether it commits atomically. Test-only: it lets the external tests
// drive a promote whose mark fails, which the service cannot reach.
func PromoterFor(s *Services) (p interface {
	Promote(ctx context.Context, r realtime.PromoteRequest) (realtime.PromoteResult, error)
}, atomic bool, err error) {
	mp, err := newManagerPromoter(s.entityManager, txChannelsFor(s.store, s.channels))
	return mp, mp.join != nil, err
}

// OutputsFor returns the session outputs writer assembly wires into s's
// channel service. join false drops the channel store's join, as a wiring
// whose stores do not share a database has. Test-only.
func OutputsFor(s *Services, join bool) (realtime.OutputWriter, error) {
	j := txChannelsFor(s.store, s.channels)
	if !join {
		j = nil
	}
	return newManagerOutputs(s.entityManager, s.store, s.meta, j, s.aclDeclarative, time.Now)
}

// DetachChannelHintsForTest detaches s's hint endpoint, so its sends fail
// fast as a backend without hints. Test-only: the benchmark compares the two.
func DetachChannelHintsForTest(s *Services) {
	if s.channelHints != nil {
		s.channelHints.detach(s.hintAttach)
	}
}

// LockedFlowRuns returns the run store wrapper the flow engine writes
// through, over s's store, for its Create and Update only: the wrapped
// store is a placeholder those two never reach. Nil when s's store has no
// transaction a run write can join (fs, memory). Test-only.
func LockedFlowRuns(s *Services) flowrun.Store {
	r, ok := lockFlowRuns(s.store, &sqlflowrun.Store{}).(txFlowRuns)
	if !ok {
		return nil
	}
	return r
}

// JoinedFlowRuns returns a run store whose writes join the open transaction
// view of s's store, as the engine's run writes do. Test-only.
func JoinedFlowRuns(s *Services, view store.Store) (flowrun.Store, error) {
	join := joinFlowRunsFor(s.store, &sqlflowrun.Store{})
	if join == nil {
		return nil, errors.New("appbuild: this store has no transaction a run write can join")
	}
	return join(view)
}

// FlowWorkerTick runs one tick of s's flow worker, without its lock, and
// returns how many runs it advanced and how many failed. Test-only: it
// lets the external tests drive the worker on every backend. ok is false
// when s has no flow worker. The worker must not be running: a tick
// belongs to the leading goroutine.
func FlowWorkerTick(ctx context.Context, s *Services) (advanced, failed int, ok bool) {
	if s.flowWorker == nil {
		return 0, 0, false
	}
	advanced, failed = s.flowWorker.runTick(ctx)
	return advanced, failed, true
}

// TryFlowWorkerLock takes s's flow worker lock if it is free. Test-only:
// it lets the external tests check that one process leads.
func TryFlowWorkerLock(ctx context.Context, s *Services) (release func(), ok bool, err error) {
	if s.flowWorker == nil {
		return nil, false, errors.New("no flow worker")
	}
	held, ok, err := s.flowWorker.lock(ctx)
	if err != nil || !ok {
		return nil, ok, err
	}
	return held.release, true, nil
}

// LLMActionJobRun queues a background run of action on address as the
// caller bound on queueCtx, then lets its handler run it with r, through
// s's real identity wiring. The returned run executes the handler; call it
// after changing the graph to see what the job does then. Test-only.
func LLMActionJobRun(
	queueCtx context.Context, s *Services, r LLMActionRunner, action, address string,
) (run func(context.Context) error, err error) {
	q := &captureQueue{}
	kv := &mapKV{m: map[string][]byte{}}
	j := &LLMActionJobs{q: q, ident: s.llmIdentity, kv: kv}
	if err := j.EnqueueLLMAction(queueCtx, action, address, "", principal.From(queueCtx)); err != nil {
		return nil, err
	}
	h := &llmActionHolder{}
	h.r.Store(&llmActionRunnerBox{r})
	job := q.jobs[0]
	job.Retry, job.Attempt = jobs.RetryBounded, 1
	return func(ctx context.Context) error { return handleLLMActionJob(ctx, job, h, s.llmIdentity, kv) }, nil
}

type captureQueue struct{ jobs []jobs.Job }

func (q *captureQueue) Enqueue(_ context.Context, j jobs.Job) error {
	q.jobs = append(q.jobs, j)
	return nil
}

// ProposalLimiter returns the rate limiter that s shares with its successors.
// Test-only.
func ProposalLimiter(s *Services) *proposer.Limiter { return s.proposals.limiter }

// HeldIDsOn asks the held ids of s with view as the store the id is generated
// on. Test-only.
func HeldIDsOn(ctx context.Context, s *Services, view store.Store, prefix string) (int, error) {
	return reservedIDs(s.proposals, s.base.clock()).HighestReserved(ctx, view, prefix)
}

// ProposalSweepTick runs one tick of the proposal sweep that s's realtime worker
// runs, without its lock. ok is false when s has none. The worker must not be
// running. Test-only: it lets a test drive the sweep with its own clock.
func ProposalSweepTick(ctx context.Context, s *Services) (rep proposals.SweepReport, ok bool, err error) {
	if s.realtimeWorker == nil || s.realtimeWorker.proposals == nil {
		return proposals.SweepReport{}, false, nil
	}
	rep, err = s.realtimeWorker.proposals.Tick(ctx)
	return rep, true, err
}

// ProposalRows returns the questions that the proposal sweep asks of st. Test-only.
func ProposalRows(st store.Store) (proposals.StoredRows, error) { return newStoredRows(st) }

// ProposalSweepWait is how long a row of st must be gone before the sweep erases it.
func ProposalSweepWait(st store.Store) time.Duration { return proposalSweepWait(st) }

// LeadOnCue makes the realtime worker of s lead only while lead is set, check that
// every step, and tick the proposal sweep every step. Call it before
// [RunRealtimeWorker]. Test-only.
func LeadOnCue(s *Services, lead *atomic.Bool, step time.Duration) {
	w := s.realtimeWorker
	w.takeover, w.proposalEvery = step, step
	lost := errors.New("the lead was taken away")
	w.lock = func(context.Context) (heldLock, bool, error) {
		if !lead.Load() {
			return heldLock{}, false, nil
		}
		check := func(context.Context) error {
			if lead.Load() {
				return nil
			}
			return lost
		}
		return heldLock{release: func() {}, check: check}, true, nil
	}
}

// Leading reports whether the realtime worker of s leads now. Test-only.
func Leading(s *Services) bool { return s.realtimeWorker.leading.Load() }
