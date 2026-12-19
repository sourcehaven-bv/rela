package proposer_test

import (
	"context"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/proposals"
	"github.com/Sourcehaven-BV/rela/internal/proposer"
)

// noTickets reads pages only.
const noTickets = `
roles:
  agent: {read: [page]}
assignments: {alice: agent}
`

// TestDescribe_OwnCreate: an erasure leaves a create of a new entity alone, and
// so does a rename of an entity with that id. A rename onto its id shows when that
// takes the row, as it does to any writer who tries that id.
func TestDescribe_OwnCreate(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		typ, id string
		face    entity.Face
		from    string
		want    proposals.Status
	}{
		{"page", "P-7", "draft", "P-1", proposals.StatusSubmitted},
		{"note", "N-7", "", "N-1", proposals.StatusStale},
	} {
		f := newFixture(t)
		ctx, s, _ := f.open(t)
		_, err := f.w.CreateEntity(ctx, &entity.Entity{Type: tc.typ, Properties: map[string]any{"title": "x"}},
			entity.CreateOptions{ID: tc.id, Face: tc.face})
		require.NoError(t, err)
		_, err = f.w.Submit(ctx, source, s.Changeset())
		require.NoError(t, err)
		require.NoError(t, eraseEntity(ctx, f.props, tc.id, t0))
		require.NoError(t, f.props.RenameEntity(ctx, tc.id, tc.id+"0", t0))
		sum, changes, err := f.w.Describe(ctx, f.rows(t, policyYAML), source, s.Changeset())
		require.NoError(t, err)
		assert.Equal(t, proposals.StatusSubmitted, sum.Status)
		assert.Equal(t, t0.Add(proposer.SubmittedLifetime), sum.Expires)
		assert.Equal(t, entity.FormatStateRef(tc.id, tc.face), changes[0].Target)
		assert.Equal(t, proposals.OpPending, changes[0].State)

		require.NoError(t, f.props.RenameEntity(ctx, tc.from, tc.id, t0))
		sum, _, err = f.w.Describe(ctx, f.rows(t, policyYAML), source, s.Changeset())
		require.NoError(t, err)
		assert.Equal(t, tc.want, sum.Status)
	}
}

// TestFinish_ErasedMeanwhile: an erasure right before a run is submitted, or
// right after, does not change the answer about the run.
func TestFinish_ErasedMeanwhile(t *testing.T) {
	t.Parallel()
	for _, lost := range []bool{false, true} {
		f := newFixture(t)
		ctx, s, _ := f.run(t)
		_, err := f.w.PatchEntity(ctx, "T-1", setTitle("x"))
		require.NoError(t, err)
		if lost {
			f.props.lostAnswer, f.props.beforeLost = context.DeadlineExceeded, func() { f.purge(t) }
		} else {
			f.props.onTransition = func() error { f.purge(t); return nil }
		}
		got, err := f.w.Finish(ctx, s)
		require.NoError(t, err)
		assert.True(t, f.stored(t, s.Changeset()).Ops[0].Erased)
		assert.Equal(t, proposals.StatusSubmitted, got.Status)
		assert.Equal(t, t0.Add(proposer.SubmittedLifetime), got.Expires)
	}
}

// TestFinish_ErasedAndMadeAgain: an erasure after the last check of a run is
// noticed although the revision stays, and the run is stored again.
func TestFinish_ErasedAndMadeAgain(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	ctx, s, _ := f.run(t)
	_, err := f.w.CreateRelation(ctx, entity.RelationKey{From: "T-2", Type: "depends-on", To: "T-1"},
		entity.RelationOptions{Properties: map[string]any{"why": "y"}})
	require.NoError(t, err)
	run := once(func() { f.purgeAndRecreate(t) })
	f.props.set(func(h *hooked) { h.afterAppend = func() { _ = run() } })
	_, err = f.w.Finish(ctx, s)
	require.NoError(t, err)
	require.Len(t, f.props.appended, 2)
	op := f.stored(t, s.Changeset()).Ops[0]
	assert.False(t, op.Erased)
	assert.Equal(t, "T-1", op.Relation.To)
}

// TestProposer_CapsOfErased: the caps count an erased changeset as before, and
// an erased op as large as it was.
func TestProposer_CapsOfErased(t *testing.T) {
	t.Parallel()
	body := strings.Repeat("x", proposals.MaxTextBytes)
	look := func(t *testing.T, gone bool) []string {
		t.Helper()
		f := newFixture(t)
		ctx := f.alice(t)
		var answers []string
		patch := func(s *proposer.Session, id string) {
			on, _ := proposer.WithSession(ctx, s)
			_, err := f.w.PatchEntity(on, id, entity.Patch{Content: &body})
			answers = append(answers, text(err))
		}
		full, err := f.w.OpenChangeset(ctx, source, "")
		require.NoError(t, err)
		for range 4 {
			patch(full, "T-1")
		}
		for range proposals.MaxOpenPerSource - 1 {
			s, openErr := f.w.OpenChangeset(ctx, source, "")
			require.NoError(t, openErr)
			patch(s, "T-1")
		}
		f.load(t, "roles: {agent: {read: [page], create: [ticket, \"page@draft\"], update: [\"page@draft\"]}}\n"+
			"assignments: {alice: agent}\n")
		if gone {
			f.purge(t)
		}
		ctx = f.alice(t)
		for range 6 {
			patch(full, "P-1@draft")
		}
		f.clock.pass(time.Hour)
		last, err := f.w.OpenChangeset(ctx, source, "")
		require.NoError(t, err)
		patch(last, "P-1@draft")
		return answers
	}
	hidden := look(t, false)
	assert.Equal(t, hidden, look(t, true))
	assert.Contains(t, hidden[len(hidden)-2], "full")
	assert.Contains(t, hidden[len(hidden)-1], "too many")
}

// TestPatch_StoredRowWithTheIDOfACreate: T-1 got the id that the proposal
// creates. A patch is then on the stored entity, in what is stored, in what an
// erasure removes and in what its proposer is shown.
func TestPatch_StoredRowWithTheIDOfACreate(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	ctx, s, _ := f.open(t)
	_, err := f.w.CreateEntity(ctx, &entity.Entity{Type: "note", Properties: map[string]any{"title": "mine"}},
		entity.CreateOptions{ID: "N-7"})
	require.NoError(t, err)
	_, err = f.w.PatchEntity(ctx, "N-7", setTitle("mine too"))
	require.NoError(t, err)
	_, err = f.w.PatchEntity(ctx, "N-1", setTitle("before"))
	require.NoError(t, err)
	_, err = f.st.RenameFamily(ctx, "N-1", "N-7")
	require.NoError(t, err)
	require.NoError(t, f.props.RenameEntity(ctx, "N-1", "N-7", t0))
	s, err = f.w.OpenChangeset(ctx, source, s.Changeset())
	require.NoError(t, err)
	assert.Empty(t, s.Created("N-7"))
	ctx, _ = proposer.WithSession(ctx, s)
	_, err = f.w.PatchEntity(ctx, "N-7", setTitle("after"))
	require.NoError(t, err)
	_, err = f.w.CreateRelation(ctx, entity.RelationKey{From: "T-1", Type: "about", To: "N-7"}, entity.RelationOptions{})
	require.NoError(t, err)

	ops := f.stored(t, s.Changeset()).Ops
	assert.Equal(t, []int{0, 1, 0, 0, 0}, []int{ops[0].Origin, ops[1].Origin, ops[2].Origin, ops[3].Origin, ops[4].Origin})
	assert.JSONEq(t, `"before"`, string(ops[3].Values[0].Base), "the earlier patch of that row")
	assert.Zero(t, ops[4].Relation.ToOrigin)
	_, changes, err := f.w.Describe(ctx, f.rows(t, "roles: {agent: {read: [ticket]}}\nassignments: {alice: agent}\n"),
		source, s.Changeset())
	require.NoError(t, err)
	const notAvailable = "(not available)"
	for i, want := range []string{"N-7", "N-7", notAvailable, notAvailable, "T-1 about " + notAvailable} {
		assert.Equal(t, want, changes[i].Target)
	}
	require.NoError(t, eraseEntity(ctx, f.props, "N-7", t0))
	for i, op := range f.stored(t, s.Changeset()).Ops {
		assert.Equal(t, i >= 2, op.Erased, "change %d", i+1)
	}
}

// TestFinish_FaceOfErasedEntity: a run adds a face to an entity that goes while
// the run is stored. The second attempt stores it as one of a new entity, as it
// would when the run began after that.
func TestFinish_FaceOfErasedEntity(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	require.NoError(t, f.st.CreateEntity(context.Background(), &entity.Entity{
		ID: "P-5", Type: "page", Face: "published", Properties: map[string]any{"title": "x"},
	}))
	ctx, s, _ := f.run(t)
	_, err := f.w.CreateEntity(ctx, &entity.Entity{Type: "page", Properties: map[string]any{"title": "x"}},
		entity.CreateOptions{ID: "P-5", Face: "draft"})
	require.NoError(t, err)
	_, err = f.w.PatchEntity(ctx, "P-5@draft", setTitle("y"))
	require.NoError(t, err)
	gone := false
	f.props.set(func(h *hooked) {
		h.afterAppend = func() {
			if gone {
				return
			}
			gone = true
			_, delErr := f.st.DeleteFamily(ctx, "P-5", true)
			assert.NoError(t, delErr)
			assert.NoError(t, eraseEntity(ctx, f.props, "P-5", t0))
		}
	})
	_, err = f.w.Finish(ctx, s)
	require.NoError(t, err)
	require.Len(t, f.props.appended, 2)
	assert.True(t, f.props.appended[0][0].AddsFace)
	ops := f.stored(t, s.Changeset()).Ops
	assert.False(t, ops[0].AddsFace)
	assert.Equal(t, []int{0, 1}, []int{ops[0].Origin, ops[1].Origin})
	assert.Equal(t, "P-5", ops[0].Target.ID)
}

// readCounter counts the reads of what the caller can see.
type readCounter struct {
	proposer.Planner

	reads atomic.Int64
}

func (c *readCounter) Readable(ctx context.Context, refs []entity.Ref) (map[entity.Ref]bool, error) {
	c.reads.Add(1)
	return c.Planner.Readable(ctx, refs)
}

// TestFinish_ReadBudget: a run asks what its caller can read once per recorded
// op, and once for each time that it plans all of them again.
func TestFinish_ReadBudget(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	planner := &readCounter{Planner: f.deps.Planner}
	f.deps.Planner = planner
	w, err := proposer.New(f.deps)
	require.NoError(t, err)
	ctx := f.alice(t)
	s, err := w.OpenRun(ctx, "schedule:notes", proposer.RunChangesetID(runID))
	require.NoError(t, err)
	ctx, _ = proposer.WithSession(ctx, s)
	const n = 30
	for i := range n {
		_, err = w.PatchEntity(ctx, "T-1", setTitle(strconv.Itoa(i)))
		require.NoError(t, err)
	}
	recorded := planner.reads.Load()
	assert.EqualValues(t, n-1, recorded, "the first op has none before it")
	_, err = w.Finish(ctx, s)
	require.NoError(t, err)
	assert.EqualValues(t, 2, planner.reads.Load()-recorded)
}

// TestWriter_AddedFaceIsErased: the stored op says that the entity was there, so
// that an erasure takes its content. A face of a new entity stays.
func TestWriter_AddedFaceIsErased(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	ctx, s, _ := f.open(t)
	require.NoError(t, f.st.CreateEntity(ctx, &entity.Entity{
		ID: "P-5", Type: "page", Face: "published", Properties: map[string]any{"title": "x"},
	}))
	for _, id := range []string{"P-5", "P-6"} {
		_, err := f.w.CreateEntity(ctx, &entity.Entity{Type: "page", Properties: map[string]any{"title": "x"}},
			entity.CreateOptions{ID: id, Face: "draft"})
		require.NoError(t, err)
		require.NoError(t, eraseEntity(ctx, f.props, id, t0))
	}
	ops := f.stored(t, s.Changeset()).Ops
	assert.True(t, ops[0].Erased)
	assert.False(t, ops[1].Erased)
}

// TestFinish_EntityAppeared: someone else made another face of the entity that a
// run creates. The run then stores its ops as ones on that entity.
func TestFinish_EntityAppeared(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	ctx, s, _ := f.run(t)
	_, err := f.w.CreateEntity(ctx, &entity.Entity{Type: "page", Properties: map[string]any{"title": "x"}},
		entity.CreateOptions{ID: "P-5", Face: "draft"})
	require.NoError(t, err)
	_, err = f.w.CreateRelation(ctx, entity.RelationKey{From: "T-1", Type: "uses", To: "P-5"}, entity.RelationOptions{})
	require.NoError(t, err)
	require.NoError(t, f.st.CreateEntity(ctx, &entity.Entity{
		ID: "P-5", Type: "page", Face: "published", Properties: map[string]any{"title": "x"},
	}))
	_, err = f.w.Finish(ctx, s)
	require.NoError(t, err)
	ops := f.stored(t, s.Changeset()).Ops
	assert.True(t, ops[0].AddsFace)
	assert.Zero(t, ops[1].Relation.ToOrigin)
}

// TestOpen_DropsWhatBuildsOnAStaleCreate: the ops on a create that can no longer
// be accepted do not stand in the way of ones on the stored entity.
func TestOpen_DropsWhatBuildsOnAStaleCreate(t *testing.T) {
	t.Parallel()
	about := entity.RelationKey{From: "T-1", Type: "about", To: "N-7"}
	for name, again := range map[string]ask{
		"relate": func(ctx context.Context, w *proposer.Writer) error {
			_, err := w.CreateRelation(ctx, about, entity.RelationOptions{})
			return err
		},
		"delete": func(ctx context.Context, w *proposer.Writer) error {
			_, err := w.DeleteEntity(ctx, "N-7", true)
			return err
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newFixture(t)
			ctx, s, _ := f.open(t)
			_, err := f.w.CreateEntity(ctx, &entity.Entity{Type: "note", Properties: map[string]any{"title": "mine"}},
				entity.CreateOptions{ID: "N-7"})
			require.NoError(t, err)
			if name == "relate" {
				require.NoError(t, again(ctx, f.w))
			} else {
				_, err = f.w.PatchEntity(ctx, "N-7", setTitle("mine too"))
				require.NoError(t, err)
			}
			_, err = f.st.RenameFamily(ctx, "N-1", "N-7")
			require.NoError(t, err)
			require.NoError(t, f.props.RenameEntity(ctx, "N-1", "N-7", t0))
			s, err = f.w.OpenChangeset(ctx, source, s.Changeset())
			require.NoError(t, err)
			ctx, _ = proposer.WithSession(ctx, s)
			require.NoError(t, again(ctx, f.w))
		})
	}
}
