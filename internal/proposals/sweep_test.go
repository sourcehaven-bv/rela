package proposals_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/proposals"
)

// sweepWorld is the store and the graph of one sweeper test. Every call is
// recorded, so a test can pin their number and order.
type sweepWorld struct {
	now        time.Time
	refs       []entity.Ref
	stored     map[entity.Ref]bool
	successors map[string]string
	calls      []string
	erased     []entity.Ref
	// onMissing runs at the start of each Missing call, before it answers.
	onMissing func()
	fail      map[string]error
}

func (w *sweepWorld) call(name string) error {
	w.calls = append(w.calls, name)
	return w.fail[name]
}

func (w *sweepWorld) Prune(context.Context, time.Time) error { return nil }

func (w *sweepWorld) StoredRefs(_ context.Context, after entity.Ref, limit int) ([]entity.Ref, error) {
	if err := w.call("refs"); err != nil {
		return nil, err
	}
	refs := slices.DeleteFunc(slices.Clone(w.refs), func(r entity.Ref) bool {
		return entity.CompareRefs(r, after) <= 0
	})
	slices.SortFunc(refs, entity.CompareRefs)
	return refs[:min(len(refs), limit)], nil
}

func (w *sweepWorld) RenameEntity(_ context.Context, from, to string, _ time.Time) error {
	for i := range w.refs {
		if w.refs[i].ID == from {
			w.refs[i].ID = to
		}
	}
	return w.call("rename " + from + " " + to)
}

func (w *sweepWorld) EraseEntity(_ context.Context, ref entity.Ref, _ time.Time) (int, error) {
	if err := w.call("erase"); err != nil {
		return 0, err
	}
	had := len(w.refs)
	w.refs = slices.DeleteFunc(w.refs, func(r entity.Ref) bool { return r == ref })
	return had - len(w.refs), nil
}

func (w *sweepWorld) Missing(_ context.Context, refs []entity.Ref) ([]entity.Ref, error) {
	if w.onMissing != nil {
		w.onMissing()
	}
	if err := w.call("missing"); err != nil {
		return nil, err
	}
	return slices.DeleteFunc(slices.Clone(refs), func(r entity.Ref) bool { return w.stored[r] }), nil
}

func (w *sweepWorld) IDsNow(_ context.Context, ids []string) (map[string]string, error) {
	out := map[string]string{}
	for _, id := range ids {
		if to, ok := w.successors[id]; ok {
			out[id] = to
		}
	}
	return out, w.call("successors")
}

func (w *sweepWorld) StoredSpellings(_ context.Context, ids []string) (map[string]string, error) {
	out := map[string]string{}
	for ref := range w.stored {
		for _, id := range ids {
			if strings.EqualFold(ref.ID, id) {
				out[id] = ref.ID
			}
		}
	}
	return out, w.call("spellings")
}

func newSweepWorld(t *testing.T, stored, refs []string) (*sweepWorld, *proposals.Sweeper) {
	t.Helper()
	w := &sweepWorld{
		now: time.Unix(1_800_000_000, 0), stored: map[entity.Ref]bool{}, successors: map[string]string{},
		fail: map[string]error{},
	}
	for _, id := range stored {
		w.stored[refOf(t, id)] = true
	}
	for _, id := range refs {
		w.refs = append(w.refs, refOf(t, id))
	}
	s, err := proposals.NewSweeper(proposals.SweepDeps{
		Store: w, Rows: w, Clock: func() time.Time { return w.now },
		Erased: func(_ context.Context, ref entity.Ref, n int) {
			require.Positive(t, n)
			w.erased = append(w.erased, ref)
		},
	})
	require.NoError(t, err)
	return w, s
}

func refOf(t *testing.T, text string) entity.Ref {
	t.Helper()
	ref, err := entity.ParseRef(text)
	require.NoError(t, err)
	return ref
}

// tick runs one tick after d has passed.
func (w *sweepWorld) tick(t *testing.T, s *proposals.Sweeper, d time.Duration) proposals.SweepReport {
	t.Helper()
	w.now = w.now.Add(d)
	rep, err := s.Tick(t.Context())
	require.NoError(t, err)
	return rep
}

func TestSweeper_ErasesOnlyAfterASecondLook(t *testing.T) {
	w, s := newSweepWorld(t, []string{"T-1"}, []string{"T-1", "T-2", "T-1@draft"})
	w.tick(t, s, 0)
	w.tick(t, s, proposals.SecondLook-time.Second)
	assert.Empty(t, w.erased)
	assert.Equal(t, proposals.SweepReport{Erased: 2}, w.tick(t, s, time.Second))
	assert.Equal(t, []entity.Ref{refOf(t, "T-1@draft"), refOf(t, "T-2")}, w.erased)
	assert.Equal(t, proposals.SweepReport{}, w.tick(t, s, proposals.SweepInterval))
}

// TestSweeper_KeepsWhatComesBack lets the row come back before each look that
// the sweeper takes.
func TestSweeper_KeepsWhatComesBack(t *testing.T) {
	const looks = 3
	for look := 2; look <= looks; look++ {
		t.Run(fmt.Sprintf("before look %d", look), func(t *testing.T) {
			w, s := newSweepWorld(t, nil, []string{"T-1"})
			seen := 0
			w.onMissing = func() {
				seen++
				if seen == look {
					w.stored[refOf(t, "T-1")] = true
				}
			}
			for range 5 {
				w.tick(t, s, proposals.SecondLook)
			}
			assert.GreaterOrEqual(t, seen, look)
			assert.Empty(t, w.erased)
			assert.NotContains(t, w.calls, "erase")
		})
	}
}

// TestSweeper_Renames pins that a lost rename is carried out, and that the new id
// gets its own two looks when it is gone too.
func TestSweeper_Renames(t *testing.T) {
	cases := map[string]struct {
		stored, refs []string
		successors   map[string]string
		want, erased []string
	}{
		"retired id": {
			stored: []string{"T-2", "T-2@draft"}, refs: []string{"T-1", "T-1@draft"},
			successors: map[string]string{"T-1": "T-2"}, want: []string{"T-2", "T-2@draft"},
		},
		"other case": {stored: []string{"t-1"}, refs: []string{"T-1"}, want: []string{"t-1"}},
		"retired id, then other case": {
			stored: []string{"t-2"}, refs: []string{"T-1"}, successors: map[string]string{"T-1": "T-2"},
			want: []string{"t-2"},
		},
		"state gone under the new id": {
			stored: []string{"T-2"}, refs: []string{"T-1", "T-1@draft"}, successors: map[string]string{"T-1": "T-2"},
			want: []string{"T-2"}, erased: []string{"T-2@draft"},
		},
		"new id gone too": {
			refs: []string{"T-1"}, successors: map[string]string{"T-1": "T-2"}, want: []string{}, erased: []string{"T-2"},
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			w, s := newSweepWorld(t, tc.stored, tc.refs)
			w.successors = tc.successors
			assert.Positive(t, w.tick(t, s, 0).Renamed)
			assert.Empty(t, w.erased)
			w.tick(t, s, proposals.SecondLook)
			texts := func(refs []entity.Ref) []string {
				out := []string{}
				for _, r := range refs {
					out = append(out, r.String())
				}
				return out
			}
			assert.Equal(t, tc.want, texts(w.refs))
			assert.ElementsMatch(t, tc.erased, texts(w.erased))
		})
	}
}

// TestSweeper_RenameFoundLate pins that an id that the second look finds behind a
// rename is not erased on that look.
func TestSweeper_RenameFoundLate(t *testing.T) {
	w, s := newSweepWorld(t, nil, []string{"T-1"})
	w.tick(t, s, 0)
	w.successors["T-1"] = "T-2"
	assert.Equal(t, proposals.SweepReport{Renamed: 1}, w.tick(t, s, proposals.SecondLook))
	assert.Equal(t, proposals.SweepReport{Erased: 1}, w.tick(t, s, proposals.SecondLook))
	assert.Equal(t, []entity.Ref{refOf(t, "T-2")}, w.erased)
}

// TestSweeper_Cost pins one read of the entities per page when nothing is gone,
// and a fixed number when all of it is.
func TestSweeper_Cost(t *testing.T) {
	var ids []string
	for i := range 2 * proposals.MaxPage {
		ids = append(ids, fmt.Sprintf("T-%04d", i))
	}
	w, s := newSweepWorld(t, ids, ids)
	w.tick(t, s, 0)
	assert.Equal(t, []string{"refs", "missing", "refs", "missing", "refs"}, w.calls)

	w, s = newSweepWorld(t, nil, ids)
	w.tick(t, s, 0)
	page := []string{"refs", "missing", "successors", "spellings"}
	assert.Equal(t, slices.Concat(page, page, []string{"refs"}), w.calls)
	w.calls = nil
	w.tick(t, s, time.Second)
	assert.Empty(t, w.calls, "nothing is due")
}

// TestSweeper_GoesOnAfterAnError pins that a failure loses neither the rows that
// were found nor the scan.
func TestSweeper_GoesOnAfterAnError(t *testing.T) {
	boom := errors.New("down")
	w, s := newSweepWorld(t, nil, []string{"T-1", "T-2"})
	w.fail["missing"] = boom
	_, err := s.Tick(t.Context())
	require.ErrorIs(t, err, boom)
	delete(w.fail, "missing")
	w.tick(t, s, time.Second)
	w.fail["erase"] = boom
	w.now = w.now.Add(proposals.SecondLook)
	_, err = s.Tick(t.Context())
	require.ErrorIs(t, err, boom)
	assert.Empty(t, w.erased)
	delete(w.fail, "erase")
	assert.Equal(t, proposals.SweepReport{Erased: 2}, w.tick(t, s, time.Second))
}

func TestSweeper_Reset(t *testing.T) {
	w, s := newSweepWorld(t, nil, []string{"T-1"})
	w.tick(t, s, 0)
	s.Reset()
	w.tick(t, s, proposals.SecondLook)
	assert.Empty(t, w.erased, "a new leader starts with a first look")
	w.tick(t, s, proposals.SecondLook)
	assert.Len(t, w.erased, 1)
}

func TestNewSweeper_RejectsNil(t *testing.T) {
	w := &sweepWorld{}
	full := proposals.SweepDeps{
		Store: w, Rows: w, Clock: time.Now, Erased: func(context.Context, entity.Ref, int) {},
	}
	for name, drop := range map[string]func(*proposals.SweepDeps){
		"store":  func(d *proposals.SweepDeps) { d.Store = nil },
		"rows":   func(d *proposals.SweepDeps) { d.Rows = nil },
		"clock":  func(d *proposals.SweepDeps) { d.Clock = nil },
		"erased": func(d *proposals.SweepDeps) { d.Erased = nil },
	} {
		t.Run(name, func(t *testing.T) {
			d := full
			drop(&d)
			_, err := proposals.NewSweeper(d)
			require.Error(t, err)
		})
	}
}

// TestSweeper_RecheckReadsPerChunk pins that the last look before the erasure
// reads the store once per small chunk of rows, not once per row.
func TestSweeper_RecheckReadsPerChunk(t *testing.T) {
	gone := make([]string, 40)
	for i := range gone {
		gone[i] = fmt.Sprintf("T-%d", i)
	}
	w, s := newSweepWorld(t, nil, gone)
	w.tick(t, s, 0)
	w.calls = nil
	assert.Equal(t, proposals.SweepReport{Erased: len(gone)}, w.tick(t, s, proposals.SecondLook))
	misses := 0
	for _, c := range w.calls {
		if c == "missing" {
			misses++
		}
	}
	assert.LessOrEqual(t, misses, 4, "one read of the batch, and one per chunk of 16")
}

// TestSweeper_Wait pins that a store can ask for a longer absence.
func TestSweeper_Wait(t *testing.T) {
	w := &sweepWorld{now: time.Unix(1_800_000_000, 0), stored: map[entity.Ref]bool{}, fail: map[string]error{},
		refs: []entity.Ref{refOf(t, "T-1")}}
	s, err := proposals.NewSweeper(proposals.SweepDeps{
		Store: w, Rows: w, Clock: func() time.Time { return w.now }, Wait: proposals.LongLook,
		Erased: func(_ context.Context, ref entity.Ref, _ int) { w.erased = append(w.erased, ref) },
	})
	require.NoError(t, err)
	w.tick(t, s, 0)
	assert.Zero(t, w.tick(t, s, proposals.LongLook-time.Minute).Erased)
	assert.Equal(t, 1, w.tick(t, s, time.Minute).Erased)
}

// TestSweeper_Held pins that a held row is not erased but stays a suspect, and
// that a tick whose Held fails does nothing.
func TestSweeper_Held(t *testing.T) {
	w := &sweepWorld{now: time.Unix(1_800_000_000, 0), stored: map[entity.Ref]bool{}, fail: map[string]error{},
		refs: []entity.Ref{refOf(t, "T-1@draft"), refOf(t, "T-2")}}
	var held []entity.Ref
	var heldErr error
	s, err := proposals.NewSweeper(proposals.SweepDeps{
		Store: w, Rows: w, Clock: func() time.Time { return w.now },
		Erased: func(_ context.Context, ref entity.Ref, _ int) { w.erased = append(w.erased, ref) },
		Held:   func(context.Context) ([]entity.Ref, error) { return held, heldErr },
	})
	require.NoError(t, err)
	w.tick(t, s, 0)
	held = []entity.Ref{refOf(t, "T-1@draft")}
	assert.Equal(t, 1, w.tick(t, s, proposals.SecondLook).Erased)
	assert.Equal(t, []entity.Ref{refOf(t, "T-2")}, w.erased)

	heldErr, held = errors.New("the journal cannot be read"), nil
	w.calls = nil
	w.now = w.now.Add(proposals.SecondLook)
	_, err = s.Tick(t.Context())
	require.ErrorIs(t, err, heldErr)
	assert.Empty(t, w.calls)

	heldErr = nil
	assert.Equal(t, 1, w.tick(t, s, 0).Erased, "still a suspect")
}
