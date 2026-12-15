package appbuild_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Sourcehaven-BV/rela/internal/acl"
	"github.com/Sourcehaven-BV/rela/internal/appbuild"
	"github.com/Sourcehaven-BV/rela/internal/canonical"
	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/metamodel"
	"github.com/Sourcehaven-BV/rela/internal/principal"
	"github.com/Sourcehaven-BV/rela/internal/proposals"
	"github.com/Sourcehaven-BV/rela/internal/proposer"
	"github.com/Sourcehaven-BV/rela/internal/writemode"
)

// TestReassembly_ReadsProposalLifetimes pins that a schema reload changes how
// long the next changeset stays open.
func TestReassembly_ReadsProposalLifetimes(t *testing.T) {
	root, svc, kept := proposingProject(t, proposeScript)
	schema := filepath.Join(root, "schema.yaml")
	write := func(openFor string) {
		require.NoError(t, os.WriteFile(schema, []byte(proposeSchema+"proposals: {open_for: "+openFor+"}\n"), 0o600))
	}
	write("3d")
	base, err := appbuild.NewSharedBase(svc.Base().Config())
	require.NoError(t, err)
	first, err := base.ForReassembly(svc).Assemble(svc.Store(), svc.Searcher(), svc.VisibleSearcher(), nil)
	require.NoError(t, err)
	t.Cleanup(first.CloseAssembly)
	assert.Equal(t, 3*24*time.Hour, openFor(t, first, kept))

	write("5d")
	base, err = appbuild.NewSharedBase(first.Base().Config())
	require.NoError(t, err)
	next, err := base.ForReassembly(first).Assemble(first.Store(), first.Searcher(), first.VisibleSearcher(), nil)
	require.NoError(t, err)
	t.Cleanup(next.CloseAssembly)
	assert.Equal(t, 5*24*time.Hour, openFor(t, next, kept))
}

// openFor proposes a note through svc and returns how long its changeset
// stays open.
func openFor(t *testing.T, svc *appbuild.Services, kept proposals.Store) time.Duration {
	t.Helper()
	ctx := writemode.With(principal.With(context.Background(),
		principal.Principal{User: "alice", Tool: principal.ToolMCP}), writemode.Propose)
	w := appbuild.Proposals(svc).Writer
	s, err := w.OpenChangeset(ctx, "mcp", "")
	require.NoError(t, err)
	ctx, _ = proposer.WithSession(ctx, s)
	_, err = w.CreateEntity(ctx, &entity.Entity{Type: "note", Properties: map[string]any{"title": "n"}},
		entity.CreateOptions{})
	require.NoError(t, err)
	cs, err := kept.Get(context.Background(), s.Changeset(), time.Now())
	require.NoError(t, err)
	return cs.Expires.Sub(cs.Updated)
}

// TestProposalLifetimeCaps pins that the schema accepts no lifetime that the
// proposal store refuses.
func TestProposalLifetimeCaps(t *testing.T) {
	assert.Equal(t, proposals.MaxLifetime, metamodel.MaxProposalLifetime)
}

// TestBodyFieldNames pins the body's name in a validator to the one acl.yaml
// uses, so a hidden body never goes back into the hash.
func TestBodyFieldNames(t *testing.T) {
	assert.Equal(t, acl.ContentField, canonical.BodyField)
}
