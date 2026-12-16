//go:build !postgres && !sqlite

package appbuild_test

import (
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
