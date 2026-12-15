package proposer_test

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/proposals"
	"github.com/Sourcehaven-BV/rela/internal/proposer"
	"github.com/Sourcehaven-BV/rela/internal/visibility"
)

// seesAll is the policy while alice can read the targets of the life table,
// and losesSight is the one after.
const (
	seesAll = `
roles:
  agent:
    read: ["ticket", "page", "asset"]
    create: ["ticket", "asset", "page@draft", "page@published"]
    update: ["ticket", "asset", "page@draft", "page@published"]
    delete: ["ticket", "asset", "page@draft", "page@published"]
assignments: {alice: agent}
`
	losesSight = `
roles:
  agent:
    read: ["ticket"]
    create: ["ticket", "asset", "page@draft", "page@published"]
    update: ["ticket"]
    delete: ["ticket"]
assignments: {alice: agent}
`
)

// The entities that the life table hides or deletes.
var targets = []string{"A-1", "P-3"}

// life is one changeset from its first op to its end. It writes down every
// answer that the proposer gets.
type life struct {
	f *fixture
	// kept is the session that a stdio client holds on to. Nil: each write
	// opens the changeset again.
	kept    *proposer.Session
	id      string
	policy  string
	answers []string
	// page reports that the page P-7, which the changeset creates, is stored.
	page bool
}

type step struct {
	name string
	do   func(t *testing.T, l *life) any
}

// newLife starts a changeset in a project with the asset A-1, the page P-3
// that has a draft only, and relations from and to both.
func newLife(t *testing.T, keeps bool) *life {
	t.Helper()
	ctx := context.Background()
	l := &life{f: newFixture(t), policy: seesAll}
	for _, e := range []*entity.Entity{
		{ID: "A-1", Type: "asset", Content: "asset body", Properties: map[string]any{"title": "stored", "code": "s"}},
		{ID: "P-3", Type: "page", Face: "draft", Properties: map[string]any{"title": "Draft"}},
		{ID: "A-5", Type: "asset", Properties: map[string]any{"title": "the highest number"}},
	} {
		require.NoError(t, l.f.st.CreateEntity(ctx, e))
	}
	for _, key := range []entity.RelationKey{
		{From: "A-1", Type: "uses", To: "T-2"}, {From: "T-1", Type: "uses", To: "A-1"},
		{From: "T-1", Type: "uses", To: "P-3"},
	} {
		_, err := l.f.st.CreateRelation(ctx, key, nil)
		require.NoError(t, err)
	}
	l.f.load(t, l.policy)
	s, err := l.f.w.OpenChangeset(l.f.alice(t), source, "")
	require.NoError(t, err)
	if keeps {
		l.kept = s
	}
	l.id = s.Changeset()
	_, err = l.f.w.CreateEntity(l.on(t, s), ticket("first"), entity.CreateOptions{})
	require.NoError(t, err)
	return l
}

func (l *life) on(t *testing.T, s *proposer.Session) context.Context {
	t.Helper()
	ctx, _ := proposer.WithSession(l.f.alice(t), s)
	return ctx
}

// resolve looks up the targets as a write tool does before it proposes: in the
// graph, and then among the rows that s creates.
func (l *life) resolve(t *testing.T, s *proposer.Session) []any {
	t.Helper()
	ctx := l.f.alice(t)
	rows, err := visibility.WithCreatedRows(l.f.rows(t, l.policy), s)
	require.NoError(t, err)
	var out []any
	for _, addr := range []string{"A-1", "P-3", "P-3@draft", "P-3@published", "T-003"} {
		ref, refErr := rows.WriteTarget(ctx, addr)
		row, rowErr := rows.Row(ctx, addr)
		require.NoError(t, rowErr)
		out = append(out, ref.String(), text(refErr), row)
	}
	return out
}

// show is every answer that changes nothing.
func (l *life) show(t *testing.T) any {
	t.Helper()
	ctx := l.f.alice(t)
	sum, changes, err := l.f.w.Describe(ctx, l.f.rows(t, l.policy), source, l.id)
	listed, _, listErr := l.f.w.List(ctx, source, "")
	require.NoError(t, listErr)
	return []any{sum, changes, text(err), listed}
}

func text(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

func (l *life) take(t *testing.T, s step) {
	t.Helper()
	got := s.do(t, l)
	raw, err := json.Marshal([]any{s.name, got, l.show(t)})
	require.NoError(t, err)
	l.answers = append(l.answers, strings.ReplaceAll(string(raw), l.id, "CS"))
}

// hide takes away the caller's sight of the targets.
var hide = step{"hide", func(t *testing.T, l *life) any {
	t.Helper()
	l.policy = losesSight
	l.f.load(t, l.policy)
	return nil
}}

// erase deletes the targets, and removes what the proposals copied from them.
func (l *life) erase(t *testing.T) {
	t.Helper()
	ctx := context.Background()
	l.erasePage(t)
	for _, id := range targets {
		_, err := l.f.st.DeleteFamily(ctx, id, true)
		require.NoError(t, err)
		require.NoError(t, eraseEntity(ctx, l.f.props, id, l.f.clock.Now()))
	}
}

// erasePage deletes the draft of P-7, its only stored state. The manager then
// calls the hook of the state before the hook of the entity.
func (l *life) erasePage(t *testing.T) {
	t.Helper()
	if !l.page {
		return
	}
	ctx, now := context.Background(), l.f.clock.Now()
	draft := entity.Ref{ID: "P-7", Face: "draft"}
	_, err := l.f.st.DeleteFamily(ctx, draft.ID, true)
	require.NoError(t, err)
	_, err = l.f.props.EraseEntity(ctx, draft, now)
	require.NoError(t, err)
	require.NoError(t, eraseEntity(ctx, l.f.props, draft.ID, now))
	l.page = false
}

// storePage stores the draft of P-7, as accepting op 2 does.
var storePage = step{"store page", func(t *testing.T, l *life) any {
	t.Helper()
	require.NoError(t, l.f.st.CreateEntity(context.Background(),
		&entity.Entity{ID: "P-7", Type: "page", Face: "draft", Properties: map[string]any{"title": "new"}}))
	l.page = true
	return nil
}}

// keep leaves the targets as they are.
func (*life) keep(*testing.T) {}

// rename gives the targets another id, as someone who still sees them can do.
func (l *life) rename(t *testing.T) {
	t.Helper()
	ctx := context.Background()
	for from, to := range map[string]string{"A-1": "A-2", "P-3": "P-4"} {
		_, err := l.f.st.RenameFamily(ctx, from, to)
		require.NoError(t, err)
		require.NoError(t, l.f.props.RenameEntity(ctx, from, to, l.f.clock.Now()))
	}
}

type ask = func(ctx context.Context, w *proposer.Writer) error

// asks are the writes that name a target.
func asks() map[string]ask {
	body := "x"
	patch := func(addr string, p entity.Patch) ask {
		return func(ctx context.Context, w *proposer.Writer) error {
			_, err := w.PatchEntity(ctx, addr, p)
			return err
		}
	}
	relate := func(from, to string) ask {
		return func(ctx context.Context, w *proposer.Writer) error {
			_, err := w.CreateRelation(ctx, entity.RelationKey{From: from, Type: "uses", To: to},
				entity.RelationOptions{Properties: map[string]any{"why": "y"}})
			return err
		}
	}
	unrelate := func(from, to string) ask {
		return func(ctx context.Context, w *proposer.Writer) error {
			return w.DeleteRelation(ctx, entity.RelationKey{From: from, Type: "uses", To: to})
		}
	}
	code := func(v string) entity.Patch { return entity.Patch{Properties: map[string]any{"code": v}} }
	return map[string]ask{
		"patch":       patch("A-1", setTitle("x")),
		"unique":      patch("A-1", code("u")),
		"body":        patch("A-1", entity.Patch{Content: &body}),
		"draft":       patch("P-3@draft", setTitle("x")),
		"relate from": relate("A-1", "T-1"),
		"relate to":   relate("T-2", "A-1"),
		"relate both": relate("A-1", "P-3"),
		"unrelate":    unrelate("A-1", "T-2"),
		"unrelate to": unrelate("T-1", "P-3"),
		"delete": func(ctx context.Context, w *proposer.Writer) error {
			_, err := w.DeleteEntity(ctx, "A-1", true)
			return err
		},
		"delete face": func(ctx context.Context, w *proposer.Writer) error {
			_, err := w.DeleteEntityFace(ctx, "P-3", "draft", true)
			return err
		},
		"new page": func(ctx context.Context, w *proposer.Writer) error {
			_, err := w.CreateEntity(ctx, &entity.Entity{Type: "page", Properties: map[string]any{"title": "new"}},
				entity.CreateOptions{ID: "P-7", Face: "draft"})
			return err
		},
		"new page published": func(ctx context.Context, w *proposer.Writer) error {
			_, err := w.CreateEntity(ctx, &entity.Entity{Type: "page", Properties: map[string]any{"title": "out"}},
				entity.CreateOptions{ID: "P-7", Face: "published"})
			return err
		},
		"new face": func(ctx context.Context, w *proposer.Writer) error {
			_, err := w.CreateEntity(ctx, &entity.Entity{Type: "page", Properties: map[string]any{"title": "new"}},
				entity.CreateOptions{ID: "P-3", Face: "published"})
			return err
		},
		"patch new face": patch("P-3@published", setTitle("newer")),
		"relate new":     relate("T-2", "P-3"),
		"same code": func(ctx context.Context, w *proposer.Writer) error {
			_, err := w.CreateEntity(ctx, &entity.Entity{Type: "asset", Properties: map[string]any{"code": "u"}},
				entity.CreateOptions{})
			return err
		},
		"own":        patch("T-003", setTitle("again")),
		"patch own":  patch("A-006", setTitle("mine")),
		"relate own": relate("T-003", "T-1"),
	}
}

// writes returns a step per name of [asks]. Its answer is the receipt or the
// refusal.
func writes(names ...string) []step {
	all := asks()
	out := make([]step, len(names))
	for i, name := range names {
		do := all[name]
		out[i] = step{name, func(t *testing.T, l *life) any {
			t.Helper()
			s, err := l.f.w.OpenChangeset(l.f.alice(t), source, l.id)
			if err != nil {
				return text(err)
			}
			if l.kept != nil {
				require.NoError(t, l.kept.Refresh(s))
				s = l.kept
			}
			found := l.resolve(t, s)
			ctx, call := proposer.WithSession(l.f.alice(t), s)
			err = do(ctx, l.f.w)
			return []any{call.Receipts(), text(err), found}
		}}
	}
	return out
}

var submit = step{"submit", func(t *testing.T, l *life) any {
	t.Helper()
	sum, err := l.f.w.Submit(l.f.alice(t), source, l.id)
	return []any{sum, text(err)}
}}

var withdraw = step{"withdraw", func(t *testing.T, l *life) any {
	t.Helper()
	return text(l.f.w.Withdraw(l.f.alice(t), source, l.id))
}}

func pass(d time.Duration) step {
	return step{"pass " + d.String(), func(_ *testing.T, l *life) any { l.f.clock.pass(d); return nil }}
}

// What a reviewer does. The proposer gets no answer to that, but sees the
// result.
const heldFor = 10 * time.Minute

func claimToken(seq int) string { return strings.Repeat("t", 30) + fmt.Sprintf("%02d", seq) }

func claims(seqs ...int) step {
	return step{fmt.Sprint("claim ", seqs), func(t *testing.T, l *life) any {
		t.Helper()
		now := l.f.clock.Now()
		for _, seq := range seqs {
			_, err := l.f.props.ClaimOps(context.Background(), l.id, proposals.Claim{
				Seqs: []int{seq}, By: "carol", Token: claimToken(seq), Until: now.Add(heldFor),
			}, now)
			require.NoError(t, err)
		}
		return nil
	}}
}

func completes(seq int, st proposals.OpState) step {
	return step{fmt.Sprint("complete ", seq, st), func(t *testing.T, l *life) any {
		t.Helper()
		now := l.f.clock.Now()
		_, err := l.f.props.CompleteOps(context.Background(), l.id, claimToken(seq),
			[]proposals.Result{{Seq: seq, State: st}}, now.Add(60*24*time.Hour), now)
		require.NoError(t, err)
		return nil
	}}
}

func releases(seq int) step {
	return step{fmt.Sprint("release ", seq), func(t *testing.T, l *life) any {
		t.Helper()
		require.NoError(t, l.f.props.ReleaseOps(context.Background(), l.id, claimToken(seq), l.f.clock.Now()))
		return nil
	}}
}

// rejects rejects op seq. A lapsed claim of an ordinary op is taken over
// first, as the store asks; that of an erased one cannot be.
func rejects(seq int) step {
	return step{fmt.Sprint("reject ", seq), func(t *testing.T, l *life) any {
		t.Helper()
		now, ctx := l.f.clock.Now(), context.Background()
		until := now.Add(60 * 24 * time.Hour)
		_, err := l.f.props.RejectOps(ctx, l.id, []int{seq}, "carol", until, now)
		if err == nil {
			return nil
		}
		claims(seq).do(t, l)
		return completes(seq, proposals.OpRejected).do(t, l)
	}}
}

// live runs steps, with change before step at; -1 is never.
func live(
	t *testing.T, keeps bool, steps []step, at int, change func(l *life, t *testing.T),
) []string {
	t.Helper()
	l := newLife(t, keeps)
	for i, s := range steps {
		if i == at {
			change(l, t)
		}
		l.take(t, s)
	}
	return l.answers
}

// compareLives runs steps with the targets hidden from the hide step on, and
// again with a delete, and with a rename, before each step after it. The caller
// must get the same answers.
func compareLives(t *testing.T, keeps bool, steps []step) {
	t.Helper()
	compareLivesAfter(t, keeps, hide, steps)
}

// compareLivesAfter is compareLives with the first change after step from.
func compareLivesAfter(t *testing.T, keeps bool, from step, steps []step) {
	t.Helper()
	hidden := live(t, keeps, steps, -1, nil)
	named := func(name string) int { return slices.IndexFunc(steps, func(s step) bool { return s.name == name }) }
	for _, before := range hidden[:named(hide.name)] {
		assert.NotContains(t, before, `[null,"`, "the caller could make this change")
	}
	start := named(from.name)
	for what, change := range map[string]func(*life, *testing.T){"deleted": (*life).erase, "renamed": (*life).rename} {
		for at := start + 1; at < len(steps); at++ {
			got := live(t, keeps, steps, at, change)
			for i := range hidden {
				if hidden[i] != got[i] {
					assert.Equal(t, hidden[i], got[i], "%s before %q, the answer to step %d, %q", what, steps[at].name, i,
						steps[i].name)
					return
				}
			}
		}
	}
}

// ends are the ways in which a review goes. Op 1 is a create of the caller, op
// 2 the first that names a target.
func ends() map[string][]step {
	day := 24 * time.Hour
	week, month := []step{pass(6 * day), pass(2 * day)}, []step{pass(22 * day), pass(40 * day)}
	withdrawn := slices.Concat([]step{withdraw, withdraw}, week, month)
	return map[string][]step{
		"never submitted": slices.Concat([]step{withdraw}, week),
		"left open":       week,
		"left alone":      slices.Concat([]step{submit}, week, month),
		"withdrawn":       slices.Concat([]step{submit}, withdrawn),
		"target rejected": slices.Concat([]step{submit, rejects(2)}, withdrawn),
		"own rejected":    slices.Concat([]step{submit, rejects(1)}, withdrawn),
		"all rejected":    slices.Concat([]step{submit, rejects(1), rejects(2), rejects(3)}, withdrawn),
		"own accepted":    slices.Concat([]step{submit, claims(1), completes(1, proposals.OpAccepted)}, withdrawn),
		"released":        slices.Concat([]step{submit, claims(1), releases(1)}, withdrawn),
	}
}

// TestHiddenLooksDeleted: a proposer who lost sight of an entity gets the same
// answers whether it still exists, got another id or was deleted, at any moment
// after that. One signal is left out, because an ordinary live write gives it too:
// a generated id follows the highest stored number, and so tells whether a hidden
// entity with that number is still there. A-5 stays the highest here.
func TestHiddenLooksDeleted(t *testing.T) {
	t.Parallel()
	later := writes("patch", "unique", "body", "draft", "relate from", "relate to", "relate both", "unrelate",
		"unrelate to", "delete", "delete face", "same code", "own", "patch own", "relate own")
	again := writes("patch new face", "relate new", "new face", "patch new face", "relate new", "new face", "draft")
	first := map[string][]step{}
	for _, name := range []string{
		"patch", "unique", "body", "draft", "relate from", "relate to", "relate both", "unrelate", "unrelate to",
		"delete", "delete face", "new face", "relate new",
	} {
		first[name] = writes(name)
	}
	first["new face and patch"] = writes("new face", "patch new face")
	first["new face and relate"] = writes("new face", "relate new")
	first["all of one"] = writes("patch", "body", "unique", "relate to", "draft", "new face", "patch new face")
	for _, keeps := range []bool{false, true} {
		for _, name := range slices.Sorted(maps.Keys(first)) {
			t.Run(fmt.Sprintf("later writes, %s, kept %t", name, keeps), func(t *testing.T) {
				t.Parallel()
				compareLives(t, keeps, slices.Concat(first[name], []step{hide}, later, []step{submit}))
				compareLives(t, keeps, slices.Concat(first[name], []step{hide}, again, later, []step{submit}))
			})
		}
	}
	for _, name := range slices.Sorted(maps.Keys(first)) {
		for _, end := range slices.Sorted(maps.Keys(ends())) {
			t.Run(fmt.Sprintf("%s, %s", name, end), func(t *testing.T) {
				t.Parallel()
				steps := slices.Concat(first[name], writes("own"), []step{hide}, ends()[end])
				compareLives(t, false, steps)
			})
		}
	}
	t.Run("one state of a new entity accepted", func(t *testing.T) {
		t.Parallel()
		accepted := []step{submit, claims(2), completes(2, proposals.OpAccepted), storePage}
		compareLives(t, false, slices.Concat(writes("new page", "new page published"), accepted,
			[]step{hide}, ends()["left open"], []step{withdraw}))
	})
	t.Run("hidden from the start", func(t *testing.T) {
		t.Parallel()
		compareLives(t, false, slices.Concat([]step{hide}, again, later, ends()["all rejected"]))
	})
}

// TestHiddenLooksDeleted_DuringReview: the same when the sight or the entity
// goes while a reviewer is at work on the target.
func TestHiddenLooksDeleted_DuringReview(t *testing.T) {
	t.Parallel()
	after := []step{withdraw, pass(8 * 24 * time.Hour), pass(60 * 24 * time.Hour)}
	for name, review := range map[string][]step{
		"accepted":         {claims(2), hide, completes(2, proposals.OpAccepted)},
		"accepted before":  {claims(2), completes(2, proposals.OpAccepted), hide},
		"released":         {claims(2), hide, withdraw, releases(2), withdraw},
		"lapsed":           {claims(2), hide, withdraw, pass(heldFor), rejects(2), rejects(1)},
		"lapsed, accepted": {claims(2), hide, pass(heldFor), completes(2, proposals.OpAccepted), rejects(1)},
		"lapsed, withdraw": {claims(2), hide, pass(heldFor), withdraw},
	} {
		for _, first := range []string{"patch", "relate from", "relate both", "unrelate", "delete", "new face", "draft"} {
			t.Run(name+", "+first, func(t *testing.T) {
				t.Parallel()
				compareLives(t, false, slices.Concat(writes(first), []step{submit}, review, after))
			})
		}
	}
}

// TestHiddenLooksDeleted_AcceptBesideOwn: accepting a change of a lost entity
// does not show in a create of the same id that the proposer made after the loss.
// An entity that is gone before the claim cannot be accepted, so the change
// comes after it.
func TestHiddenLooksDeleted_AcceptBesideOwn(t *testing.T) {
	t.Parallel()
	claim := claims(2)
	for _, first := range []string{"draft", "relate both", "unrelate to", "delete face", "new face", "relate new"} {
		for name, end := range map[string][]step{
			"accepted": {completes(2, proposals.OpAccepted)},
			"lapsed":   {pass(heldFor), rejects(2)},
		} {
			t.Run(first+", "+name, func(t *testing.T) {
				t.Parallel()
				compareLivesAfter(t, false, claim, slices.Concat(writes(first), []step{hide},
					writes("new face", "patch new face"), []step{submit, claim}, end, []step{withdraw}))
			})
		}
	}
}

// TestHiddenLooksDeleted_Run: the same for a run of a script, which keeps its
// changes in memory until the end.
func TestHiddenLooksDeleted_Run(t *testing.T) {
	t.Parallel()
	all := asks()
	later := []string{"patch", "relate to", "patch new face", "new face", "patch new face", "relate new", "own", "same code"}
	run := func(t *testing.T, first string, after int, change func(*life, *testing.T)) []any {
		t.Helper()
		l := newLife(t, false)
		start, s, _ := l.f.run(t)
		_, err := l.f.w.CreateEntity(start, ticket("mine"), entity.CreateOptions{})
		require.NoError(t, err)
		if first != "" {
			require.NoError(t, all[first](start, l.f.w))
		}
		var out []any
		lose := func() {
			hide.do(t, l)
			change(l, t)
		}
		for i, name := range later {
			if i == after {
				lose()
			}
			if i >= after {
				ctx, call := proposer.WithSession(l.f.alice(t), s)
				out = append(out, text(all[name](ctx, l.f.w)), call.Receipts(), l.resolve(t, s))
			}
		}
		if after == len(later) {
			lose()
		}
		ctx := l.f.alice(t)
		sum, err := l.f.w.Finish(ctx, s)
		out = append(out, sum, text(err))
		if err == nil {
			_, changes, showErr := l.f.w.Describe(ctx, l.f.rows(t, l.policy), "schedule:notes", s.Changeset())
			require.NoError(t, showErr)
			out = append(out, changes)
		}
		return out
	}
	for _, first := range []string{"", "patch", "relate to", "unrelate", "delete", "new face", "delete face"} {
		for after := range len(later) + 1 {
			t.Run(fmt.Sprintf("%s, lost before %d", first, after), func(t *testing.T) {
				t.Parallel()
				hidden := run(t, first, after, (*life).keep)
				assert.Equal(t, hidden, run(t, first, after, (*life).erase), "deleted")
				assert.Equal(t, hidden, run(t, first, after, (*life).rename), "renamed")
			})
		}
	}
}
