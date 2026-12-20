package fsstore

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/fswatch"
	storage "github.com/Sourcehaven-BV/rela/internal/storage/raw"
	"github.com/Sourcehaven-BV/rela/internal/storage/rooted"
	"github.com/Sourcehaven-BV/rela/internal/storage/storagetest"
	"github.com/Sourcehaven-BV/rela/internal/store"
)

// TestWatcher_CaseOnlyRename_IgnoresOldSpelling pins BUG-XU5O0WO's
// watcher half: after a case-only rename the disk still opens the old
// name, and its event must not bring back the old entity or relation.
func TestWatcher_CaseOnlyRename_IgnoresOldSpelling(t *testing.T) {
	ctx := context.Background()
	fsys := storagetest.NewCaseInsensitiveFS(storage.NewMemFS())
	rooted, err := rooted.New(fsys, "/")
	require.NoError(t, err)
	s, err := New(Config{
		FS:           fsys,
		Rooted:       rooted,
		EntitiesKey:  "entities",
		RelationsKey: "relations",
		CacheKey:     ".rela",
		Schemas: map[string]store.EntityTypeSchema{
			"requirement": {Plural: "requirements"},
			"solution":    {Plural: "solutions"},
		},
	})
	require.NoError(t, err)
	defer func() { require.NoError(t, s.Close()) }()

	require.NoError(t, s.CreateEntity(ctx, entity.New("REQ-a", "requirement")))
	require.NoError(t, s.CreateEntity(ctx, entity.New("SOL-1", "solution")))
	_, err = s.CreateRelation(ctx, entity.RelationKey{From: "SOL-1", Type: "implements", To: "REQ-a"}, nil)
	require.NoError(t, err)
	_, err = s.RenameFamily(ctx, "REQ-a", "REQ-A")
	require.NoError(t, err)

	ch, cancel := s.Subscribe(16)
	defer cancel()
	s.handleExternalEvents([]fswatch.Event{
		{Path: "/entities/requirements/REQ-a.md", Op: fswatch.OpRename},
		{Path: "/relations/SOL-1--implements--REQ-a.md", Op: fswatch.OpRename},
	})

	assert.Empty(t, drainEvents(ch))
	_, err = s.GetEntity(ctx, entity.Ref{ID: "REQ-a"})
	require.ErrorIs(t, err, store.ErrNotFound)
	_, err = s.GetRelation(ctx, entity.RelationKey{From: "SOL-1", Type: "implements", To: "REQ-a"})
	require.ErrorIs(t, err, store.ErrNotFound)
	_, err = s.GetRelation(ctx, entity.RelationKey{From: "SOL-1", Type: "implements", To: "REQ-A"})
	require.NoError(t, err)
}
