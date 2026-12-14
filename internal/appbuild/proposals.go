package appbuild

import (
	"context"
	"fmt"
	"time"

	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/entitymanager"
	"github.com/Sourcehaven-BV/rela/internal/proposals"
	"github.com/Sourcehaven-BV/rela/internal/proposer"
)

// proposalsShared is what every assembly of one process shares for proposals:
// the store, and the limiter, so that a config reload does not reset it. See
// [SharedBase.ForReassembly].
//
// No production build has one yet. TKT-45J3MAF adds it, and first has to solve
// two things:
//
//   - The manager asks for the held ids inside a store transaction (see
//     [entitymanager.ReservedIDs]). A store on the same connection pool, as
//     pgproposals is, would then wait there for a second connection.
//   - One option is for one project or tenant. A [SharedBase] that assembles
//     several tenants with it would show them each other's proposals.
type proposalsShared struct {
	store   proposals.Store
	limiter *proposer.Limiter
}

// WithProposals lets a client in proposal mode propose its changes, and keeps
// the proposals in store. Without it such a client is refused every write. The
// entity manager then also leaves out the ids that open proposals hold. Make
// the option once per process; a reload keeps its store and rate limit. No
// production build passes it yet, see [proposalsShared].
//
// Nil: ignored; nothing can be proposed.
func WithProposals(store proposals.Store) Option {
	shared := proposalsShared{store: store, limiter: proposer.NewLimiter()}
	return func(o *options) {
		if store != nil {
			o.seams.proposals = shared
		}
	}
}

// reservedIDs is the manager's view of the proposal store.
//
// Nil: returned without [WithProposals].
func (b *SharedBase) reservedIDs() entitymanager.ReservedIDs {
	if b.opts.seams.proposals.store == nil {
		return nil
	}
	return heldIDs{store: b.opts.seams.proposals.store, now: b.clock()}
}

// heldIDs adapts [proposals.Store] to [entitymanager.ReservedIDs].
type heldIDs struct {
	store proposals.Store
	now   func() time.Time
}

func (h heldIDs) HighestReserved(ctx context.Context, prefix string) (int, error) {
	return h.store.HighestReserved(ctx, prefix, h.now())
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
// [Services.EntityManager] and has no relation gate of its own: stdio MCP and
// the scheduler. Every check of the manager still applies. The ACL decides for
// the scheduler; stdio MCP runs without one.
//
// Nil: returned without [WithProposals].
func Proposals(s *Services) *Proposing { return s.proposing }

// ProposalsThrough is [Proposals] for a transport with its own live writer and
// relation gate. A relation that edges refuses cannot be proposed either.
//
// Nil: returned without [WithProposals], and with an error. live and edges are
// rejected.
//
//nolint:nilnil // nil without an error is the documented answer when nothing can be proposed
func ProposalsThrough(
	s *Services, live proposer.Mutations, edges entitymanager.RowRefEdgeGate,
) (*Proposing, error) {
	if s.base == nil || s.base.opts.seams.proposals.store == nil {
		return nil, nil
	}
	planner, err := entitymanager.NewChangesets(s.entityManager, edges)
	if err != nil {
		return nil, fmt.Errorf("appbuild: proposals: %w", err)
	}
	shared := s.base.opts.seams.proposals
	w, err := proposer.New(proposer.Deps{
		Planner: planner, Store: shared.store, IDs: s.store, Audit: s.audit, Limiter: shared.limiter,
		Clock: proposalClock(s.base.clock()),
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

// noEdgeGate is the relation gate of a transport that has none.
type noEdgeGate struct{}

func (noEdgeGate) RelationCreatable(context.Context, *entity.Entity, string) (bool, error) {
	return true, nil
}

func (noEdgeGate) RelationRemovable(context.Context, *entity.Entity, string) (bool, error) {
	return true, nil
}
