package appbuildtest

import (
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

// WithProposals makes the entity manager leave out the ids that the open
// proposals in st hold, through the adapter that assembly gives a production
// manager ([appbuild.HeldIDs]). A test can then build an
// [entitymanager.Changesets] on it.
func WithProposals(st proposals.Store) Option {
	return func(c *testConfig) { c.proposals = st }
}
