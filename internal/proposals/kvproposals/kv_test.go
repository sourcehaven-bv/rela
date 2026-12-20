package kvproposals

import (
	"context"
	"os"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/filelock"
	"github.com/Sourcehaven-BV/rela/internal/proposals"
	"github.com/Sourcehaven-BV/rela/internal/proposals/proposalstest"
	"github.com/Sourcehaven-BV/rela/internal/state"
	storage "github.com/Sourcehaven-BV/rela/internal/storage/raw"
	"github.com/Sourcehaven-BV/rela/internal/storage/rooted"
)

func newMemKV(t *testing.T) state.KV {
	t.Helper()
	mem := storage.NewMemFS()
	require.NoError(t, mem.MkdirAll("/root", 0o755))
	rfs, err := rooted.New(mem, "/root")
	require.NoError(t, err)
	return state.NewFSKV(rfs)
}

func TestConformance(t *testing.T) {
	t.Parallel()
	proposalstest.RunAll(t, func(t *testing.T) proposals.Store {
		t.Helper()
		s, err := New(newMemKV(t), filelock.ProcessPrivate{})
		require.NoError(t, err)
		return s
	})
}

func TestConcurrency(t *testing.T) {
	t.Parallel()
	proposalstest.RunConcurrency(t, func(t *testing.T) proposals.Store {
		t.Helper()
		s, err := New(newMemKV(t), filelock.ProcessPrivate{})
		require.NoError(t, err)
		return s
	})
}

func TestNewRejectsNil(t *testing.T) {
	t.Parallel()
	_, err := New(nil, filelock.ProcessPrivate{})
	require.Error(t, err)
	_, err = New(newMemKV(t), nil)
	require.Error(t, err)
}

func TestSecondHandleSeesWrites(t *testing.T) {
	t.Parallel()
	kv := newMemKV(t)
	a, err := New(kv, filelock.ProcessPrivate{})
	require.NoError(t, err)
	b, err := New(kv, filelock.ProcessPrivate{})
	require.NoError(t, err)
	ctx := context.Background()
	cs, err := a.Create(ctx, proposalstest.NewChangeset(proposals.Proposer{Identity: "x", UserKey: "x"}, 1), proposalstest.T0)
	require.NoError(t, err)
	got, err := b.Get(ctx, cs.ID, proposalstest.T0)
	require.NoError(t, err)
	require.Equal(t, cs.ID, got.ID)
}

func TestCorruptDocumentIsAnError(t *testing.T) {
	t.Parallel()
	kv := newMemKV(t)
	require.NoError(t, kv.Put(context.Background(), StateKey, []byte("{")))
	s, err := New(kv, filelock.ProcessPrivate{})
	require.NoError(t, err)
	_, err = s.Get(context.Background(), "CS-000001", proposalstest.T0)
	require.ErrorContains(t, err, "not valid JSON")
}

func TestEraseEntity_AtRest(t *testing.T) {
	t.Parallel()
	kv := newMemKV(t)
	s, err := New(kv, filelock.ProcessPrivate{})
	require.NoError(t, err)
	proposalstest.RunErasedAtRest(t, s, func() string {
		raw, getErr := kv.Get(context.Background(), StateKey)
		require.NoError(t, getErr)
		return string(raw)
	})
}

// TestUpkeep_WritesNothingWithoutAChange: every delete in the graph runs the
// hook, so a project without proposals must not get a document from it.
func TestUpkeep_WritesNothingWithoutAChange(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	kv := newMemKV(t)
	s, err := New(kv, filelock.ProcessPrivate{})
	require.NoError(t, err)
	n, err := s.EraseEntity(ctx, entity.Ref{ID: "T-1"}, proposalstest.T0)
	require.NoError(t, err)
	require.Zero(t, n)
	require.NoError(t, s.RenameEntity(ctx, "T-1", "T-2", proposalstest.T0))
	_, err = s.PurgeProposer(ctx, "someone")
	require.NoError(t, err)
	_, err = kv.Get(ctx, StateKey)
	require.ErrorIs(t, err, os.ErrNotExist)
}
