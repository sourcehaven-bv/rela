package storetest

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strconv"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/store"
)

// RunSequenceTests checks how a store numbers a sequence property
// (TKT-YGCBXGR). The number after the highest stored one is right on every
// store. A backend that declares [Capabilities.Sequences] also remembers a
// number whose entity is gone.
func RunSequenceTests(t *testing.T, f Factory, declared bool) {
	key := store.SequenceKey{Type: "feature", Property: "number", Period: "2026"}
	text := store.SequenceText{Prefix: "F/2026/", Suffix: "/x"}
	value := func(n int64) string { return fmt.Sprintf("F/2026/%03d/x", n) }
	create := func(t *testing.T, s store.Store, id, typ, number string) {
		t.Helper()
		e := entity.New(id, typ)
		e.SetString("title", id)
		e.SetString("number", number)
		require.NoError(t, s.CreateEntity(ctx(), e))
	}
	next := func(t *testing.T, s store.Store) int64 {
		t.Helper()
		n, err := store.NextSequenceNumber(ctx(), s, key, text, value)
		require.NoError(t, err)
		return n
	}

	t.Run("DeclaredMatchesImplementation", func(t *testing.T) {
		_, implements := f(t).(store.SequenceProvider)
		assert.Equal(t, declared, implements,
			"Capabilities.Sequences must match whether the store implements store.SequenceProvider")
	})

	t.Run("StartsAtOne", func(t *testing.T) {
		assert.EqualValues(t, 1, next(t, f(t)))
	})

	t.Run("FollowsTheHighestStoredNumber", func(t *testing.T) {
		s := f(t)
		create(t, s, "FEAT-001", "feature", value(9))
		create(t, s, "FEAT-002", "feature", value(10))
		for i, other := range []string{
			"F/2025/900/x", "F/2026/900", "F/2026/9a/x", "F/2026//x", "F/2026/-90/x", "F/2026/ 90/x",
			"F/2026/99999999999999999999/x", "F/2026/" + fmt.Sprintf("%040d", 90) + "/x", "f/2026/900/x", "F/2026/x", "",
			"F/2026/९९/x",
		} {
			create(t, s, "FEAT-1"+strconv.Itoa(10+i), "feature", other)
		}
		create(t, s, "TASK-001", "task", value(500))
		assert.EqualValues(t, 11, next(t, s))
	})

	t.Run("IgnoresAnImplausiblyHighNumber", func(t *testing.T) {
		s := f(t)
		create(t, s, "FEAT-001", "feature", value(math.MaxInt64))
		create(t, s, "FEAT-002", "feature", value(1_000_000_000_000_000))
		create(t, s, "FEAT-003", "feature", value(7))
		assert.EqualValues(t, 8, next(t, s))
		create(t, s, "FEAT-004", "feature", value(999_999_999_999_999))
		n, err := store.NextFreeSequenceNumber(ctx(), s, key, text)
		require.NoError(t, err)
		assert.EqualValues(t, 1_000_000_000_000_000, n)
	})

	t.Run("PassesAnImportedBlockInOneScan", func(t *testing.T) {
		s := f(t)
		p, ok := s.(store.SequenceProvider)
		if !ok {
			t.Skip("no counters")
		}
		for n := range int64(50) {
			create(t, s, fmt.Sprintf("FEAT-%03d", n+1), "feature", value(n+1))
		}
		require.NoError(t, p.Sequences().Advance(ctx(), key, 1))
		counted := &countedSequences{Store: s, counter: p.Sequences()}
		assert.EqualValues(t, 51, next(t, counted))
		assert.Equal(t, 1, counted.scans, "scans for the highest number")
	})

	t.Run("RunsOut", func(t *testing.T) {
		s := f(t)
		p, ok := s.(store.SequenceProvider)
		if !ok {
			t.Skip("no counters")
		}
		require.NoError(t, p.Sequences().Advance(ctx(), key, math.MaxInt64))
		assert.Zero(t, next(t, s))
		n, err := store.NextFreeSequenceNumber(ctx(), s, key, text)
		require.NoError(t, err)
		assert.Zero(t, n)
	})

	t.Run("CountsSoftDeletedRows", func(t *testing.T) {
		s := f(t)
		sd, ok := s.(store.SoftDeleteProvider)
		if !ok {
			t.Skip("no soft delete")
		}
		create(t, s, "FEAT-001", "feature", value(4))
		_, err := sd.SoftDelete().MarkDeleted(ctx(), "FEAT-001", "someone")
		require.NoError(t, err)
		assert.EqualValues(t, 5, next(t, s))
	})

	if declared {
		runSequenceCounterTests(t, f, key, value, create, next)
	}
}

func runSequenceCounterTests(
	t *testing.T, f Factory, key store.SequenceKey, value func(int64) string,
	create func(t *testing.T, s store.Store, id, typ, number string),
	next func(t *testing.T, s store.Store) int64,
) {
	last := func(t *testing.T, s store.Store, key store.SequenceKey) int64 {
		t.Helper()
		n, _, err := sequencesOf(t, s).Last(ctx(), key)
		require.NoError(t, err)
		return n
	}

	t.Run("AdvanceNeverLowers", func(t *testing.T) {
		s := f(t)
		require.NoError(t, store.AdvanceSequence(ctx(), s, key, 7))
		require.NoError(t, store.AdvanceSequence(ctx(), s, key, 3))
		assert.EqualValues(t, 8, next(t, s))
		other := key
		other.Period = "2027"
		assert.Zero(t, last(t, s, other))
	})

	t.Run("PassesOverATakenNumber", func(t *testing.T) {
		s := f(t)
		require.NoError(t, store.AdvanceSequence(ctx(), s, key, 7))
		create(t, s, "FEAT-001", "feature", value(20))
		assert.EqualValues(t, 8, next(t, s), "number 8 is free")
		create(t, s, "FEAT-002", "feature", value(8))
		assert.EqualValues(t, 21, next(t, s), "number 8 is taken")
	})

	t.Run("PassesOverASoftDeletedNumber", func(t *testing.T) {
		s := f(t)
		require.NoError(t, store.AdvanceSequence(ctx(), s, key, 7))
		create(t, s, "FEAT-001", "feature", value(8))
		sd, ok := s.(store.SoftDeleteProvider)
		require.True(t, ok, "the store has no soft delete")
		_, err := sd.SoftDelete().MarkDeleted(ctx(), "FEAT-001", "someone")
		require.NoError(t, err)
		assert.EqualValues(t, 9, next(t, s))
	})

	t.Run("AdvanceRollsBackWithItsTx", func(t *testing.T) {
		s := f(t)
		failed := errors.New("stop")
		err := s.Tx(ctx(), func(view store.Store) error {
			require.NoError(t, store.AdvanceSequence(ctx(), view, key, 1))
			assert.EqualValues(t, 2, next(t, view))
			return failed
		})
		require.ErrorIs(t, err, failed)
		assert.EqualValues(t, 1, next(t, s))
	})

	t.Run("Renames", func(t *testing.T) {
		s := f(t)
		counter := sequencesOf(t, s)
		renamed, moved := key, key
		renamed.Property = "code"
		moved.Type = "task"
		require.NoError(t, counter.Advance(ctx(), key, 9))
		require.NoError(t, counter.Advance(ctx(), renamed, 4))
		for range 2 {
			require.NoError(t, counter.RenameProperty(ctx(), key.Type, key.Property, renamed.Property))
		}
		assert.EqualValues(t, 9, last(t, s, renamed))
		assert.Zero(t, last(t, s, key))

		require.NoError(t, counter.Advance(ctx(), key, 5))
		require.NoError(t, counter.RenameType(ctx(), key.Type, moved.Type, true))
		assert.EqualValues(t, 5, last(t, s, moved))
		assert.EqualValues(t, 5, last(t, s, key))
		require.NoError(t, counter.Advance(ctx(), key, 6))
		for range 2 {
			require.NoError(t, counter.RenameType(ctx(), key.Type, moved.Type, false))
		}
		assert.EqualValues(t, 6, last(t, s, moved))
		assert.Zero(t, last(t, s, key))
	})
}

func sequencesOf(t *testing.T, s store.Store) store.SequenceCounter {
	t.Helper()
	p, ok := s.(store.SequenceProvider)
	require.True(t, ok, "the store keeps no sequence counters")
	return p.Sequences()
}

// countedSequences counts the reads of the highest stored number.
type countedSequences struct {
	store.Store
	counter store.SequenceCounter
	scans   int
}

func (c *countedSequences) Sequences() store.SequenceCounter {
	return countedCounter{c.counter, &c.scans}
}

type countedCounter struct {
	store.SequenceCounter
	scans *int
}

func (c countedCounter) Highest(ctx context.Context, typ, property string, text store.SequenceText) (int64, error) {
	*c.scans++
	return c.SequenceCounter.Highest(ctx, typ, property, text)
}
