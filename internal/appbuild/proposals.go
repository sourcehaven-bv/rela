package appbuild

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"path/filepath"
	"time"

	"github.com/Sourcehaven-BV/rela/internal/entitymanager"
	"github.com/Sourcehaven-BV/rela/internal/filelock"
	"github.com/Sourcehaven-BV/rela/internal/project"
	"github.com/Sourcehaven-BV/rela/internal/proposals"
	"github.com/Sourcehaven-BV/rela/internal/proposals/kvproposals"
	"github.com/Sourcehaven-BV/rela/internal/proposer"
	storage "github.com/Sourcehaven-BV/rela/internal/storage/raw"
	"github.com/Sourcehaven-BV/rela/internal/store"
)

// proposalsShared is the proposal store of one assembled store and its rate
// limit. A re-assembly reuses both (see [SharedBase.ForReassembly]), so a
// config reload resets neither. Each tenant's store gets its own.
type proposalsShared struct {
	store   proposals.Store
	limiter *proposer.Limiter
	// join returns the store on the connection of a store view, so the manager
	// asks for held ids inside its own transaction. Nil when store serves every
	// view.
	join func(ctx context.Context, view store.Store) (proposals.Store, error)
	// off reports that the backend has no place for proposals. A
	// re-assembly keeps it, so the error is logged once.
	off bool
}

// on returns the proposal store to ask on view.
func (p proposalsShared) on(ctx context.Context, view store.Store) (proposals.Store, error) {
	if p.join == nil {
		return p.store, nil
	}
	return p.join(ctx, view)
}

// WithProposals replaces the proposal store that assembly picks from the
// entity store. It is for tests: production builds pick the store themselves
// (see [proposalsFor]). Make the option once per process; a reload keeps its
// store and rate limit.
//
// Nil: ignored; assembly picks the store.
func WithProposals(store proposals.Store) Option {
	shared := proposalsShared{store: store, limiter: proposer.NewLimiter()}
	return func(o *options) {
		if store != nil {
			o.seams.proposals = shared
		}
	}
}

// WithProposalsFrom makes an assembly that opens its store again keep the
// proposal store and rate limit of prev, as [SharedBase.ForReassembly] does
// for one that reuses the store. The Configure save of the filesystem build
// passes it, because it discovers the project again over the same cache
// directory.
//
// Nil: ignored; assembly picks the store.
func WithProposalsFrom(prev *Services) Option {
	return func(o *options) {
		if prev != nil && (prev.proposals.store != nil || prev.proposals.off) {
			o.seams.proposals = prev.proposals
		}
	}
}

// proposalsFor returns the proposal store of an assembly over st: the
// predecessor's on a re-assembly, else the [WithProposals] one, else the
// backend of st (see [proposalBackend]).
//
// Off: returned, with no store, when st has no place to keep proposals;
// nothing can be proposed then.
func proposalsFor(base *SharedBase, st store.Store) (proposalsShared, error) {
	if base.proposals.store != nil || base.proposals.off {
		return base.proposals, nil
	}
	if base.opts.seams.proposals.store != nil || base.opts.seams.proposals.off {
		return base.opts.seams.proposals, nil
	}
	shared, err := proposalBackend(base.cfg.FS, base.cfg.Paths, st)
	if err != nil || shared.store == nil {
		return shared, err
	}
	shared.limiter = proposer.NewLimiter()
	return shared, nil
}

// proposalBackend picks the proposal store for st: the store's own on the
// postgres build (see storeProposalsFor), else the KV backend over the
// node-local cache directory, as for piles. An in-memory project without a
// cache directory keeps them in memory.
//
// Off: returned, with an error log, when a project on disk has no cache
// directory. Proposals in memory would lose the ids they hold on a restart,
// and a later create could take one.
func proposalBackend(fs storage.FS, paths *project.Context, st store.Store) (proposalsShared, error) {
	if shared, ok, err := storeProposalsFor(st); ok || err != nil {
		return shared, err
	}
	localKV, err := buildStateKV(fs, paths)
	if err != nil {
		return proposalsShared{}, err
	}
	if _, nop := localKV.(nopKV); nop {
		if !inMemoryFS(fs) {
			slog.Error("proposals: no cache directory; the proposal store is off and nothing can be proposed")
			return proposalsShared{off: true}, nil
		}
		localKV = memoryKV()
	}
	locker, err := proposalsLocker(fs, paths)
	if err != nil {
		return proposalsShared{}, err
	}
	kept, err := kvproposals.New(localKV, locker)
	if err != nil {
		return proposalsShared{}, err
	}
	return proposalsShared{store: kept}, nil
}

// proposalsLockFile is the lock file next to the proposals document in the
// cache directory.
const proposalsLockFile = "proposals.lock"

// proposalsLocker returns the cross-process lock of the proposals document,
// for the reason pilesLocker gives.
func proposalsLocker(fs storage.FS, paths *project.Context) (kvproposals.Locker, error) {
	if inMemoryFS(fs) {
		return filelock.ProcessPrivate{}, nil
	}
	return filelock.New(filepath.Join(paths.CacheDir, proposalsLockFile))
}

// reservedIDs is the manager's view of p.
//
// Nil: returned when p has no store.
func reservedIDs(p proposalsShared, now func() time.Time) entitymanager.ReservedIDs {
	if p.store == nil {
		return nil
	}
	return heldIDs{shared: p, now: now}
}

// HeldIDs is the [entitymanager.ReservedIDs] that assembly gives the entity
// manager, over a proposal store that serves every store view. It is for a
// test that builds its own manager.
//
// Nil: rejected for p.
func HeldIDs(p proposals.Store) (entitymanager.ReservedIDs, error) {
	if p == nil {
		return nil, errors.New("appbuild: HeldIDs: the proposal store is required")
	}
	return heldIDs{shared: proposalsShared{store: p}, now: time.Now}, nil
}

// heldIDs adapts a proposal store to [entitymanager.ReservedIDs].
type heldIDs struct {
	shared proposalsShared
	now    func() time.Time
}

func (h heldIDs) HighestReserved(ctx context.Context, st store.Store, prefix string) (int, error) {
	p, err := h.shared.on(ctx, st)
	if err != nil {
		return 0, err
	}
	return p.HighestReserved(ctx, prefix, h.now())
}

// Proposing is the proposing side of one transport.
type Proposing struct {
	// Writer opens, submits and lists the changesets of the caller.
	Writer *proposer.Writer
	// Mutations replaces the transport's live entity writer. It writes live,
	// or proposes when the caller is in proposal mode.
	Mutations *proposer.Switch
}

// Proposals returns the proposing side of a transport that writes through
// [Services.EntityManager]: stdio MCP and the scheduler. Every check of the
// manager still applies, its relation rules included. The ACL decides for the
// scheduler; stdio MCP runs without one.
//
// Nil: returned when the assembly has no proposal store.
func Proposals(s *Services) *Proposing { return s.proposing }

// ProposalsThrough is [Proposals] for a transport with its own live writer.
// The planner asks the same relation rules as a live write.
//
// Nil: returned without an error when the assembly has no proposal store.
// live is rejected.
//
//nolint:nilnil // nil without an error is the documented answer when nothing can be proposed
func ProposalsThrough(s *Services, live proposer.Mutations) (*Proposing, error) {
	if s.base == nil || s.proposals.store == nil {
		return nil, nil
	}
	planner, err := entitymanager.NewChangesets(s.entityManager)
	if err != nil {
		return nil, fmt.Errorf("appbuild: proposals: %w", err)
	}
	shared := s.proposals
	w, err := proposer.New(proposer.Deps{
		Planner: planner, Store: shared.store, IDs: s.store, Audit: s.audit, Limiter: shared.limiter,
		Clock: proposalClock(s.base.clock()), Lifetimes: s.meta.ProposalLifetimes,
	})
	if err != nil {
		return nil, fmt.Errorf("appbuild: proposals: %w", err)
	}
	sw, err := proposer.NewSwitch(live, w)
	if err != nil {
		return nil, fmt.Errorf("appbuild: proposals: %w", err)
	}
	return &Proposing{Writer: w, Mutations: sw}, nil
}

// proposalClock is the clock of the assembly as a [proposer.Clock].
type proposalClock func() time.Time

func (c proposalClock) Now() time.Time { return c() }

// ProposalCloser binds the close decision to the same policy and store as the proposer.
// Nil: rejected, including a deployment without proposal storage.
func ProposalCloser(s *Services) (*proposer.Closer, error) {
	if s == nil || s.base == nil {
		return nil, errors.New("closing changesets requires assembled services")
	}
	return proposer.NewCloser(proposer.CloseDeps{Store: s.proposals.store, Policy: s.acl,
		Clock: proposalClock(s.base.clock()), Audit: s.audit})
}
