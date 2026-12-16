//go:build !postgres && !sqlite

package appbuild_test

import (
	"context"
	"log/slog"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Sourcehaven-BV/rela/internal/appbuild"
	"github.com/Sourcehaven-BV/rela/internal/audit"
	"github.com/Sourcehaven-BV/rela/internal/project"
	"github.com/Sourcehaven-BV/rela/internal/script"
	"github.com/Sourcehaven-BV/rela/internal/storage"
)

// TestProposals_OffWithoutCacheDir pins that a project on disk without a cache
// directory runs without a proposal store. One in memory would lose the ids it
// holds on a restart. The sqlite build refuses to open without one.
func TestProposals_OffWithoutCacheDir(t *testing.T) {
	logs := countErrors(t)
	root := t.TempDir()
	writeMetamodelBody(t, root, keeperSchema)
	fs := storage.NewSafeFS(storage.NewOsFS())
	paths, err := project.Discover(root, fs)
	require.NoError(t, err)
	paths.CacheDir = ""
	svc, err := appbuild.New(appbuild.Config{
		FS: fs, Paths: paths, ScriptEngine: script.NewEngine(), Audit: audit.Nop{},
	}, appbuild.WithBackgroundAutomationJobs())
	require.NoError(t, err)
	t.Cleanup(func() { _ = svc.Close() })
	assert.Nil(t, appbuild.ProposalStore(svc))
	assert.Nil(t, appbuild.Proposals(svc))
	assert.Nil(t, appbuild.ProposalUpkeep(svc))
	_, ok, err := appbuild.ProposalSweepTick(t.Context(), svc)
	require.NoError(t, err)
	assert.False(t, ok)

	base, err := appbuild.NewSharedBase(svc.Base().Config())
	require.NoError(t, err)
	next, err := base.ForReassembly(svc).Assemble(svc.Store(), svc.Searcher(), svc.VisibleSearcher(), nil)
	require.NoError(t, err)
	t.Cleanup(next.CloseAssembly)
	assert.Nil(t, appbuild.ProposalStore(next))
	assert.Equal(t, 1, logs(), "a re-assembly does not log the missing store again")
}

// countErrors counts the error logs about the proposal store until the test
// ends.
func countErrors(t *testing.T) func() int {
	t.Helper()
	h := &errorCounter{}
	prev := slog.Default()
	slog.SetDefault(slog.New(h))
	t.Cleanup(func() { slog.SetDefault(prev) })
	return h.count
}

type errorCounter struct {
	mu sync.Mutex
	n  int
}

func (h *errorCounter) Enabled(context.Context, slog.Level) bool { return true }
func (h *errorCounter) WithAttrs([]slog.Attr) slog.Handler       { return h }
func (h *errorCounter) WithGroup(string) slog.Handler            { return h }

func (h *errorCounter) Handle(_ context.Context, r slog.Record) error {
	if r.Level == slog.LevelError && strings.HasPrefix(r.Message, "proposals:") {
		h.mu.Lock()
		h.n++
		h.mu.Unlock()
	}
	return nil
}

func (h *errorCounter) count() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.n
}

// TestProposals_FromPrevious pins that an assembly that opens its store again,
// as the Configure save of the filesystem build does, keeps the proposal store
// and rate limit of the one it replaces.
func TestProposals_FromPrevious(t *testing.T) {
	root := t.TempDir()
	writeMetamodelBody(t, root, keeperSchema)
	open := func(opts ...appbuild.Option) *appbuild.Services {
		fs := storage.NewSafeFS(storage.NewOsFS())
		paths, err := project.Discover(root, fs)
		require.NoError(t, err)
		svc, err := appbuild.New(appbuild.Config{
			FS: fs, Paths: paths, ScriptEngine: script.NewEngine(), Audit: audit.Nop{},
		}, opts...)
		require.NoError(t, err)
		t.Cleanup(func() { _ = svc.Close() })
		return svc
	}
	first := open()
	require.NotNil(t, appbuild.ProposalStore(first))
	next := open(appbuild.WithProposalsFrom(first))
	assert.Same(t, appbuild.ProposalStore(first), appbuild.ProposalStore(next))
	assert.Same(t, appbuild.ProposalLimiter(first), appbuild.ProposalLimiter(next))
	other := open()
	assert.NotSame(t, appbuild.ProposalLimiter(first), appbuild.ProposalLimiter(other))
}

// TestProposals_InMemoryProject pins that an in-memory project keeps its
// proposals in memory.
func TestProposals_InMemoryProject(t *testing.T) {
	root := t.TempDir()
	writeMetamodelBody(t, root, keeperSchema)
	svc, err := appbuild.NewInMemory(root)
	require.NoError(t, err)
	t.Cleanup(func() { _ = svc.Close() })
	assert.NotNil(t, appbuild.ProposalStore(svc))
}
