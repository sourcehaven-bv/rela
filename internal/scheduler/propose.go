package scheduler

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/Sourcehaven-BV/rela/internal/lua"
	"github.com/Sourcehaven-BV/rela/internal/proposer"
	"github.com/Sourcehaven-BV/rela/internal/writemode"
)

// RunProposer records the writes of one run as a proposal.
// [proposer.Writer] implements it.
type RunProposer interface {
	lua.Mutator

	OpenRun(ctx context.Context, source, id string) (*proposer.Session, error)
	Finish(ctx context.Context, s *proposer.Session, succeeded bool) (proposer.Summary, error)
}

// proposerProvider is the optional [WorkspaceProvider] capability behind
// `writes: propose`. Without it, and with a nil proposer, the entity manager
// refuses every write of such a run.
type proposerProvider interface {
	RunProposer() RunProposer
}

// errForEachProposes refuses a script that runs once per entity: every entity
// would get its own proposal, and a run would flood the reviewers.
var errForEachProposes = errors.New("scheduler: a for_each task cannot propose its changes; " +
	"let it run as a user who may write, or remove for_each")

// proposerFor returns the proposer that the writes of a run on ctx go to.
//
// Nil: returned for a live run, and for a workspace that cannot propose.
func (s *Scheduler) proposerFor(ctx context.Context) RunProposer {
	provider, ok := s.ws.(proposerProvider)
	if !ok || writemode.From(ctx) == writemode.Live {
		return nil
	}
	return provider.RunProposer()
}

// runProposing calls run with deps and ctx changed so that the writes of the
// script become one proposal. The proposal is stored and submitted only when
// run returns no error. After an error or a panic nothing is stored. A run
// whose changes an earlier attempt already submitted succeeds at once.
func (s *Scheduler) runProposing(
	ctx context.Context, w RunProposer, task TaskConfig, deps lua.WriteDeps,
	run func(ctx context.Context, deps lua.WriteDeps) error,
) error {
	source, err := proposer.ScheduleSource(task.Name)
	if err != nil {
		return err
	}
	if task.attemptKey == "" {
		return fmt.Errorf("scheduler: task %q proposes without a key for its run", task.Name)
	}
	session, err := w.OpenRun(ctx, source, proposer.RunChangesetID(task.attemptKey))
	if done, ok := errors.AsType[*proposer.AlreadyProposedError](err); ok {
		s.logger.Info("run skipped, an earlier attempt already submitted its proposal",
			"task", task.Name, "changeset", done.Changeset)
		return nil
	}
	if err != nil {
		return fmt.Errorf("the task did not start: %w", err)
	}
	defer func() { _, _ = w.Finish(ctx, session, false) }()

	deps.EntityManager, deps.Proposed = w, session
	runCtx, _ := proposer.WithSession(ctx, session)
	if runErr := run(runCtx, deps); runErr != nil {
		return runErr
	}
	sum, err := w.Finish(ctx, session, true)
	if err != nil {
		return fmt.Errorf("the changes of the task were not proposed: %w", err)
	}
	s.logger.Info("run proposed its changes", "task", task.Name, "changeset", sum.ID, "changes", sum.Changes)
	return nil
}

// attemptKeyOf returns a key that a run shares with its retries, and with no
// later scheduled run. A retry gets a new run id, so that cannot serve. What
// changes exactly when a run succeeds is lastRun, the start of the last
// successful run; a failure, a lost run and a restart leave it alone.
//
// The identity is part of the key, because a proposal belongs to it.
func attemptKeyOf(task TaskConfig, lastRun time.Time) string {
	return fmt.Sprintf("%q %q %s", task.Name, task.RunAs, lastRun.UTC().Format(time.RFC3339Nano))
}
