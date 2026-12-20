package appbuildtest

import (
	"context"
	"time"

	"github.com/Sourcehaven-BV/rela/internal/filelock"
	"github.com/Sourcehaven-BV/rela/internal/proposals"
	"github.com/Sourcehaven-BV/rela/internal/proposals/kvproposals"
	"github.com/Sourcehaven-BV/rela/internal/state"
	storage "github.com/Sourcehaven-BV/rela/internal/storage/raw"
	"github.com/Sourcehaven-BV/rela/internal/storage/rooted"
)

// TB is what [ProposalStore] uses of a test.
type TB interface {
	Helper()
	Fatal(args ...any)
}

// ProposalStore returns an empty in-memory proposal store for
// [appbuild.WithProposals].
func ProposalStore(tb TB) proposals.Store {
	tb.Helper()
	fs := storage.NewMemFS()
	if err := fs.MkdirAll("/proposals", 0o755); err != nil {
		tb.Fatal(err)
	}
	root, err := rooted.New(fs, "/proposals")
	if err != nil {
		tb.Fatal(err)
	}
	st, err := kvproposals.New(state.NewFSKV(root), filelock.ProcessPrivate{})
	if err != nil {
		tb.Fatal(err)
	}
	return st
}

// WithReservedIDs makes the entity manager leave out the ids that the open
// proposals in st hold, so a test can build an [entitymanager.Changesets] on
// it. A test that needs the whole wiring passes [appbuild.WithProposals] to a
// production constructor instead.
func WithReservedIDs(st proposals.Store) Option {
	return func(c *testConfig) { c.reserved = reservedIDs{st} }
}

type reservedIDs struct{ store proposals.Store }

func (r reservedIDs) HighestReserved(ctx context.Context, prefix string) (int, error) {
	return r.store.HighestReserved(ctx, prefix, time.Now())
}
