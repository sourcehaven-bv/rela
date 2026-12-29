package appbuild

import (
	"context"
	"log/slog"
	"time"

	"github.com/Sourcehaven-BV/rela/internal/jobs"
	"github.com/Sourcehaven-BV/rela/internal/realtime"
	"github.com/Sourcehaven-BV/rela/internal/store"
)

// workerStops transfers ownership of the workers launched before finishAssembly
// from the failed-startup cleanup to the completed Services.
type workerStops struct {
	mail        func()
	migrationGC func()
	softDelete  func()
}

func (w *workerStops) stop() {
	for _, stop := range []func(){w.mail, w.migrationGC, w.softDelete} {
		if stop != nil {
			stop()
		}
	}
	*w = workerStops{}
}

// jobQueueShutdownTimeout bounds how long [Services.Close] waits for the job
// queue to stop. A queue that will not drain must not wedge process shutdown.
//
// Build-agnostic on purpose: both tiers get the same shutdown budget, so it
// lives here rather than once per build-tagged jobqueue_*.go file.
const jobQueueShutdownTimeout = 5 * time.Second

// CloseAssembly retires this assembly's workers on schema reload. The
// successor still owns the store and search backend. Call [Services.Close]
// on the last assembly to release them. Both calls can race each other or
// repeat, but callers must stop using the assembly before retiring it.
func (s *Services) CloseAssembly() {
	s.assemblyCloseOnce.Do(s.stopBackgroundServices)
}

// stopBackgroundServices stops flow writes before the workers they feed,
// drains the job queue and finally flushes pending channel hints.
func (s *Services) stopBackgroundServices() {
	if s.flowWorker != nil {
		s.flowWorker.stop()
	}
	s.workers.stop()
	if s.recordRetentionStop != nil {
		s.recordRetentionStop()
		s.recordRetentionStop = nil
	}
	if s.versionSweep != nil {
		s.versionSweep.Stop()
		s.versionSweep = nil
	}
	if s.realtimeRecordsStop != nil {
		s.realtimeRecordsStop()
		s.realtimeRecordsStop = nil
	}
	if s.realtimeWorker != nil {
		s.realtimeWorker.stop()
	}
	if s.jobQueue != nil {
		closeJobQueue(s.jobQueue)
		s.jobQueue = nil
	}
	retireChannelHints(s)
}

// abandonFailedAssembly stops what a failed assembly (err set) started
// before it failed: the job queue, and a realtime Local it made rather than
// took from a predecessor.
//
// Nil: q and l are accepted (nothing to stop).
func abandonFailedAssembly(base *SharedBase, q jobs.Queue, l *realtime.Local, err error) {
	if err == nil {
		return
	}
	closeJobQueue(q)
	stopNewLocalOnError(base, l, err)
}

// closeJobQueue stops q within the shutdown budget. Shared by the teardown
// path and by assemble's error path, so a queue is never dropped un-closed.
//
// Nil: accepted (no-op).
func closeJobQueue(q jobs.Queue) {
	if q == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), jobQueueShutdownTimeout)
	defer cancel()
	if err := q.Close(ctx); err != nil {
		slog.Warn("appbuild: failed to close job queue", "error", err)
	}
}

// Close drains per-assembly jobs before closing scheduler state, the audit
// sink and the store. Search closes the database after its last user.
// Concurrent calls share both the teardown and its result.
func (s *Services) Close() error {
	s.closeOnce.Do(func() {
		s.CloseAssembly()

		if s.schedulerState != nil {
			_ = s.schedulerState.Close()
		}

		if s.sqlAudit != nil {
			if err := s.sqlAudit.Close(); err != nil {
				slog.Warn("appbuild: closing the audit sink failed", "error", err)
			}
		}

		if s.store != nil {
			if lc, ok := s.store.(store.Lifecycle); ok {
				// coverage-ignore-start: defensive: fsstore and memstore close without errors.
				if err := lc.Close(); err != nil {
					slog.Warn("appbuild: failed to close store", "error", err)
				}
				// coverage-ignore-end
			}
		}
		if s.searchCloser != nil {
			_ = s.searchCloser.Close()
			s.searchCloser = nil
		}
		if s.leaseShared.store != nil {
			_ = s.leaseShared.store.Close()
		}
		if s.realtimeLocal != nil {
			s.realtimeLocal.Stop()
		}
		if s.onClose != nil {
			s.onClose()
		}
	})
	return s.closeErr
}
