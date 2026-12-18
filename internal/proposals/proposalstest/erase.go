package proposalstest

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/proposals"
)

// gone is the entity that these tests erase. Every text an op copied from it
// has secret in it.
const (
	gone   = "GONE-1"
	secret = "secret"
)

// erasable returns an op of each kind that names [gone], full of its content.
func erasable(t *testing.T) map[string]proposals.Op {
	t.Helper()
	draft := mustFace(t, "draft")
	text := json.RawMessage(`"` + secret + `"`)
	values := []proposals.Value{
		{Property: "title", Base: text, Proposed: text}, {Property: "owner", Base: text, Unset: true},
	}
	body := &proposals.Text{Base: secret, Proposed: secret}
	full := func(op proposals.Op) proposals.Op {
		op.Warnings = []string{secret}
		return op
	}
	relation := func(kind proposals.OpKind, from, to string) proposals.Op {
		return proposals.Op{Kind: kind, Relation: &proposals.Relation{
			Type: "depends-on", From: entity.Ref{ID: from, Face: draft}, To: to,
		}}
	}
	relate := func(from, to string) proposals.Op {
		op := full(relation(proposals.OpRelate, from, to))
		op.Relation.Values = []proposals.Value{{Property: "why", Proposed: text}}
		op.Body = &proposals.Text{Proposed: secret}
		return op
	}
	return map[string]proposals.Op{
		"patch": full(proposals.Op{
			Kind: proposals.OpPatch, Target: entity.Ref{ID: gone, Face: draft}, Type: "page", Values: values, Body: body,
		}),
		"delete": full(proposals.Op{
			Kind: proposals.OpDelete, Target: faceless(gone), Type: "page", BaseVersion: secret,
		}),
		"added face": full(proposals.Op{
			Kind: proposals.OpCreate, Target: entity.Ref{ID: gone, Face: draft}, Type: "page", AddsFace: true,
			Values: values[:1], Body: &proposals.Text{Proposed: secret},
		}),
		"relate from":   relate(gone, "T-2"),
		"relate to":     relate("T-2", gone),
		"relate itself": relate(gone, gone),
		"unrelate from": full(relation(proposals.OpUnrelate, gone, "T-2")),
		"unrelate to":   full(relation(proposals.OpUnrelate, "T-2", gone)),
	}
}

// rawOf returns all that s gives back of changeset id.
func rawOf(t *testing.T, s proposals.Store, id string, now time.Time) string {
	t.Helper()
	ctx := context.Background()
	cs, err := s.Get(ctx, id, now)
	require.NoError(t, err)
	list, _, err := s.List(ctx, proposals.Filter{}, proposals.Page{}, now)
	require.NoError(t, err)
	raw, err := json.Marshal([]any{cs, list})
	require.NoError(t, err)
	return string(raw)
}

// requireErased checks got against before: the content and the id are gone, and
// nothing else changed.
func requireErased(t *testing.T, before, got proposals.Changeset) {
	t.Helper()
	require.Len(t, got.Ops, len(before.Ops))
	assert.Equal(t, proposals.Size(before.Ops), proposals.Size(got.Ops), "the caps count the old size")
	for i, op := range got.Ops {
		was := before.Ops[i]
		if !was.References(gone) {
			assert.Equal(t, was, op)
			continue
		}
		require.True(t, op.Erased)
		assert.False(t, op.References(gone))
		assert.Equal(t, was.Body != nil, op.Body != nil)
		names := func(vs []proposals.Value) []string {
			out := make([]string, 0, len(vs))
			for _, v := range vs {
				out = append(out, v.Property)
			}
			return out
		}
		assert.Equal(t, names(was.Values), names(op.Values))
		if r := was.Relation; r != nil {
			assert.Equal(t, r.Type, op.Relation.Type)
			assert.Equal(t, names(r.Values), names(op.Relation.Values))
			assert.Equal(t, r.From.ID == gone, op.Relation.FromErased)
			assert.Equal(t, r.To == gone, op.Relation.ToErased)
		} else {
			assert.True(t, op.TargetErased)
		}
		op.Target, op.TargetErased, op.Erased, op.ErasedBytes = was.Target, false, false, 0
		op.Values, op.Body, op.Warnings, op.BaseVersion, op.Relation =
			was.Values, was.Body, was.Warnings, was.BaseVersion, was.Relation
		assert.Equal(t, was, op, "the rest stays, the claim and the decision too")
	}
	before.Ops, got.Ops = nil, nil
	assert.Equal(t, before, got, "status, expiry and revision stay")
}

// testEraseEntity erases each kind of op, twice, and then renames something to
// the old id and back.
func testEraseEntity(t *testing.T, newStore Factory) {
	t.Helper()
	n := 0
	s := newStore(t)
	for name, op := range erasable(t) {
		n++
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			before := withOps(t, s, n, op, PatchOp("T-3"))
			require.Contains(t, rawOf(t, s, before.ID, T0), secret)
			later := T0.Add(time.Hour)
			for range 2 {
				require.NoError(t, s.EraseEntity(ctx, gone, later))
				got, err := s.Get(ctx, before.ID, later)
				require.NoError(t, err)
				requireErased(t, before, got)
				raw := rawOf(t, s, before.ID, later)
				assert.NotContains(t, raw, secret)
				assert.NotContains(t, raw, gone)
			}
			found, _, err := s.List(ctx, proposals.Filter{Entity: gone}, proposals.Page{}, later)
			require.NoError(t, err)
			assert.Empty(t, found)
			require.NoError(t, s.RenameEntity(ctx, "X-1", gone, later))
			require.NoError(t, s.RenameEntity(ctx, gone, "X-2", later))
			got, err := s.Get(ctx, before.ID, later)
			require.NoError(t, err)
			requireErased(t, before, got)
		})
	}
}

// testEraseKeepsStatus erases ops in every state, in a changeset of every
// status.
func testEraseKeepsStatus(t *testing.T, newStore Factory) {
	t.Helper()
	ctx := context.Background()
	s := newStore(t)
	op := erasable(t)["patch"]
	first := proposals.Op{Kind: proposals.OpCreate, Target: entity.Ref{ID: gone, Face: mustFace(t, "new")}, Type: "page"}
	decide := func(states ...proposals.OpState) func(id string) error {
		return func(id string) error {
			c := claim(1, 2)
			if _, err := s.ClaimOps(ctx, id, c, T0); err != nil {
				return err
			}
			_, err := s.CompleteOps(ctx, id, c.Token, []proposals.Result{
				{Seq: 1, State: states[0]}, {Seq: 2, State: states[1]},
			}, T0.Add(monthDays*day), T0)
			return err
		}
	}
	move := func(from, to proposals.Status) func(id string) error {
		return func(id string) error {
			_, err := s.Transition(ctx, id, agent, []proposals.Status{from}, to, T0.Add(day), T0)
			return err
		}
	}
	const accepted, rejected, stale = proposals.OpAccepted, proposals.OpRejected, proposals.OpStale
	n := 0
	for want, reach := range map[proposals.Status]func(id string) error{
		proposals.StatusOpen:      nil,
		proposals.StatusSubmitted: move(proposals.StatusOpen, proposals.StatusSubmitted),
		proposals.StatusWithdrawn: move(proposals.StatusSubmitted, proposals.StatusWithdrawn),
		proposals.StatusAccepted:  decide(accepted, accepted),
		proposals.StatusRejected:  decide(rejected, rejected),
		proposals.StatusPartial:   decide(accepted, rejected),
		proposals.StatusStale:     decide(stale, stale),
	} {
		n++
		t.Run(string(want), func(t *testing.T) {
			ctx := context.Background()
			cs := openWithOps(t, s, n, op, op)
			if want != proposals.StatusOpen && want != proposals.StatusSubmitted {
				require.NoError(t, move(proposals.StatusOpen, proposals.StatusSubmitted)(cs.ID))
			}
			if reach != nil {
				require.NoError(t, reach(cs.ID))
			}
			before, err := s.Get(ctx, cs.ID, T0)
			require.NoError(t, err)
			require.Equal(t, want, before.Status)
			require.NoError(t, s.EraseEntity(ctx, gone, T0))
			got, err := s.Get(ctx, cs.ID, T0)
			require.NoError(t, err)
			requireErased(t, before, got)
		})
	}
	t.Run("accepted create", func(t *testing.T) {
		ctx := context.Background()
		before := withOps(t, s, n+1, first, op)
		_, err := s.ClaimOps(ctx, before.ID, claim(1), T0)
		require.NoError(t, err)
		before, err = s.CompleteOps(ctx, before.ID, token1, []proposals.Result{{Seq: 1, State: accepted}},
			before.Expires, T0)
		require.NoError(t, err)
		require.NoError(t, s.EraseEntity(ctx, gone, T0))
		got, err := s.Get(ctx, before.ID, T0)
		require.NoError(t, err)
		requireErased(t, before, got)
	})
}

// testEraseClaimed erases an op under a claim. The claim stays, and what ends it
// gives back no content.
func testEraseClaimed(t *testing.T, newStore Factory) {
	t.Helper()
	ctx := context.Background()
	s := newStore(t)
	op := erasable(t)["patch"]
	lapsed := claim(1).Until.Add(time.Second)
	n := 0
	for name, tc := range map[string]struct {
		end  func(id string) error
		want proposals.OpState
	}{
		"complete": {func(id string) error {
			_, err := s.CompleteOps(ctx, id, token1, []proposals.Result{{Seq: 1, State: proposals.OpAccepted}},
				T0.Add(day), T0)
			return err
		}, proposals.OpAccepted},
		"release": {func(id string) error { return s.ReleaseOps(ctx, id, token1, T0) }, proposals.OpPending},
		"reject after the claim lapsed": {func(id string) error {
			_, err := s.RejectOps(ctx, id, []int{1}, "bob", lapsed.Add(day), lapsed)
			return err
		}, proposals.OpRejected},
	} {
		n++
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			cs := withOps(t, s, n, op)
			before, err := s.ClaimOps(ctx, cs.ID, claim(1), T0)
			require.NoError(t, err)
			require.NoError(t, s.EraseEntity(ctx, gone, T0))
			got, err := s.Get(ctx, cs.ID, T0)
			require.NoError(t, err)
			requireErased(t, before, got)
			_, err = s.RejectOps(ctx, cs.ID, []int{1}, "bob", T0.Add(day), T0)
			require.ErrorIs(t, err, proposals.ErrConflict, "a live claim holds the op")
			require.NoError(t, tc.end(cs.ID))
			got, err = s.Get(ctx, cs.ID, T0)
			require.NoError(t, err)
			assert.Equal(t, tc.want, got.Ops[0].State)
			assert.Empty(t, got.Ops[0].ClaimHash)
			assert.Zero(t, got.Ops[0].ClaimUntil)
			raw := rawOf(t, s, cs.ID, T0)
			assert.NotContains(t, raw, secret)
			assert.NotContains(t, raw, gone)
			if tc.want == proposals.OpRejected {
				_, err = s.CompleteOps(ctx, cs.ID, token1, []proposals.Result{{Seq: 1, State: proposals.OpAccepted}},
					lapsed.Add(day), lapsed)
				require.ErrorIs(t, err, proposals.ErrConflict, "the claim is gone")
			}
		})
	}
}

// testEraseRefuses pins what a reviewer can do with an erased op: only reject.
func testEraseRefuses(t *testing.T, newStore Factory) {
	t.Helper()
	ctx := context.Background()
	s := newStore(t)
	cs := withOps(t, s, 1, erasable(t)["patch"], PatchOp("T-3"))
	require.NoError(t, s.EraseEntity(ctx, gone, T0))
	_, err := s.ClaimOps(ctx, cs.ID, claim(1), T0)
	require.ErrorIs(t, err, proposals.ErrConflict)
	_, err = s.ClaimOps(ctx, cs.ID, claim(1, 2), T0)
	require.ErrorIs(t, err, proposals.ErrConflict)
	body := "new"
	_, err = s.EditOp(ctx, cs.ID, 1, nil, &body, "bob", T0)
	require.ErrorIs(t, err, proposals.ErrConflict)
	value := []proposals.Value{{Property: "title", Proposed: json.RawMessage(`"x"`)}}
	_, err = s.EditOp(ctx, cs.ID, 1, value, nil, "bob", T0)
	require.ErrorIs(t, err, proposals.ErrConflict)
	_, err = s.ClaimOps(ctx, cs.ID, claim(2), T0)
	require.NoError(t, err, "the other op is as it was")
	require.NoError(t, s.ReleaseOps(ctx, cs.ID, token1, T0))
	got, err := s.RejectOps(ctx, cs.ID, []int{1, 2}, "bob", T0.Add(day), T0)
	require.NoError(t, err)
	assert.Equal(t, proposals.StatusRejected, got.Status)
}

// testEraseOtherEnd pins that a relation of which one end was erased still
// follows the other: a rename and a later erasure reach it.
func testEraseOtherEnd(t *testing.T, newStore Factory) {
	t.Helper()
	ctx := context.Background()
	s := newStore(t)
	ops := erasable(t)
	cs := withOps(t, s, 1, ops["relate from"], ops["relate to"])
	size := proposals.Size(cs.Ops)
	require.NoError(t, s.EraseEntity(ctx, gone, T0))
	require.NoError(t, s.RenameEntity(ctx, "T-2", "T-2000", T0))
	got, err := s.Get(ctx, cs.ID, T0)
	require.NoError(t, err)
	assert.Equal(t, "T-2000", got.Ops[0].Relation.To)
	assert.Equal(t, "T-2000", got.Ops[1].Relation.From.ID)
	grown := len(got.Ops) * (len("T-2000") - len("T-2"))
	assert.Equal(t, size+grown, proposals.Size(got.Ops), "as if it was not erased")
	found, _, err := s.List(ctx, proposals.Filter{Entity: "T-2000"}, proposals.Page{}, T0)
	require.NoError(t, err)
	assert.Len(t, found, 1)

	require.NoError(t, s.EraseEntity(ctx, "T-2000", T0))
	got, err = s.Get(ctx, cs.ID, T0)
	require.NoError(t, err)
	assert.Equal(t, size+grown, proposals.Size(got.Ops))
	for _, op := range got.Ops {
		assert.True(t, op.Relation.FromErased && op.Relation.ToErased)
	}
	assert.NotContains(t, rawOf(t, s, cs.ID, T0), "T-2000")
	_, err = s.RejectOps(ctx, cs.ID, []int{1, 2}, "bob", T0.Add(day), T0)
	require.NoError(t, err, "an op without any id is still one to decide on")
}

// testEraseLeavesOwnCreates pins that an undecided or rejected create of a new
// entity stays, with what builds on it.
func testEraseLeavesOwnCreates(t *testing.T, newStore Factory) {
	t.Helper()
	ctx := context.Background()
	s := newStore(t)
	draft, live := mustFace(t, "draft"), mustFace(t, "live")
	on := func(face entity.Face) proposals.Op {
		op := PatchOp(gone)
		op.Target.Face = face
		return op
	}
	own := ChosenIDOp(gone)
	own.Target.Face = draft
	onCreate, toCreate := on(draft), RelateOp("T-2", gone)
	onCreate.Origin, toCreate.Relation.ToOrigin = 3, 3
	cs := withOps(t, s, 1, RelateOp("T-2", gone), on(draft), own, onCreate, toCreate, on(live))
	require.NoError(t, s.EraseEntity(ctx, gone, T0))
	got, err := s.Get(ctx, cs.ID, T0)
	require.NoError(t, err)
	erased := make([]bool, len(got.Ops))
	for i, op := range got.Ops {
		erased[i] = op.Erased
	}
	assert.Equal(t, []bool{true, true, false, false, false, true}, erased,
		"an op from before the create is on an entity that was there")

	_, err = s.RejectOps(ctx, cs.ID, []int{3}, "bob", T0.Add(day), T0)
	require.NoError(t, err)
	require.NoError(t, s.EraseEntity(ctx, gone, T0))
	got, err = s.Get(ctx, cs.ID, T0)
	require.NoError(t, err)
	assert.Equal(t, gone, got.Ops[2].Target.ID)
}

// testEraseByOrigin pins that an op on a stored entity does not count as one on a
// create that happens to share its id, after a rename.
func testEraseByOrigin(t *testing.T, newStore Factory) {
	t.Helper()
	for name, reject := range map[string]bool{"stale create": false, "rejected create": true} {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			s := newStore(t)
			patch := erasable(t)["patch"]
			patch.Target = faceless("T-1")
			cs := withOps(t, s, 1, ChosenIDOp(gone), patch, RelateOp("T-1", "T-2"), RelateOp("T-2", "T-1"))
			if reject {
				_, err := s.RejectOps(ctx, cs.ID, []int{1}, "bob", T0.Add(day), T0)
				require.NoError(t, err)
			}
			require.NoError(t, s.RenameEntity(ctx, "T-1", gone, T0))
			require.Contains(t, rawOf(t, s, cs.ID, T0), secret)
			require.NoError(t, s.EraseEntity(ctx, gone, T0))
			assert.NotContains(t, rawOf(t, s, cs.ID, T0), secret)
			got, err := s.Get(ctx, cs.ID, T0)
			require.NoError(t, err)
			assert.False(t, got.Ops[0].Erased, "only the proposer gave this one")
			assert.True(t, got.Ops[1].TargetErased)
			assert.True(t, got.Ops[2].Relation.FromErased)
			assert.True(t, got.Ops[3].Relation.ToErased)
		})
	}
}

// testEraseAfterDecisions: op 1 adds a content state to an entity, op 2 does so
// again after the proposer lost sight of it, and op 3 builds on op 2. Once op 2 or
// 3 is accepted, all three are about a stored row. Op 1 says nothing about the
// others: its acceptance would show the proposer that the entity still existed.
func testEraseAfterDecisions(t *testing.T, newStore Factory) {
	t.Helper()
	ctx := context.Background()
	op := func(kind proposals.OpKind) proposals.Op {
		out := erasable(t)["patch"]
		out.Kind = kind
		return out
	}
	added, again, patch := op(proposals.OpCreate), op(proposals.OpCreate), op(proposals.OpPatch)
	added.AddsFace, patch.Origin = true, 2
	s := newStore(t)
	for i, tc := range []struct {
		accepted, rejected []int
		want               []bool
	}{
		{nil, nil, []bool{true, false, false}},
		{nil, []int{1, 2}, []bool{true, false, false}},
		{[]int{1, 3}, []int{2}, []bool{true, true, true}},
		{[]int{1}, []int{2}, []bool{true, false, false}},
		{[]int{1}, nil, []bool{true, false, false}},
		{[]int{2, 3}, []int{1}, []bool{true, true, true}},
	} {
		cs := withOps(t, s, i+1, added, again, patch)
		if len(tc.rejected) > 0 {
			_, err := s.RejectOps(ctx, cs.ID, tc.rejected, "bob", T0.Add(day), T0)
			require.NoError(t, err)
		}
		results := make([]proposals.Result, 0, len(tc.accepted))
		for _, seq := range tc.accepted {
			results = append(results, proposals.Result{Seq: seq, State: proposals.OpAccepted})
		}
		if len(results) > 0 {
			_, err := s.ClaimOps(ctx, cs.ID, claim(tc.accepted...), T0)
			require.NoError(t, err)
			_, err = s.CompleteOps(ctx, cs.ID, token1, results, T0.Add(day), T0)
			require.NoError(t, err)
		}
		require.NoError(t, s.EraseEntity(ctx, gone, T0))
		got, err := s.Get(ctx, cs.ID, T0)
		require.NoError(t, err)
		erased := make([]bool, 0, len(got.Ops))
		for _, op := range got.Ops {
			erased = append(erased, op.Erased)
		}
		assert.Equal(t, tc.want, erased, "accepted %v, rejected %v", tc.accepted, tc.rejected)
	}
}

// testRenameSkipsOwnCreates pins that a create that was planned as one of a new
// entity keeps its id when a stored entity with that id is renamed. A change would
// tell its proposer that such an entity exists.
func testRenameSkipsOwnCreates(t *testing.T, newStore Factory) {
	t.Helper()
	ctx := context.Background()
	s := newStore(t)
	draft := mustFace(t, "draft")
	own := ChosenIDOp(gone)
	own.Target.Face = draft
	patch, relate := PatchOp(gone), RelateOp("T-2", gone)
	patch.Target.Face, patch.Origin, relate.Relation.ToOrigin = draft, 1, 1
	before := withOps(t, s, 1, own, patch, relate, CreateOp("T-50"))
	require.NoError(t, s.RenameEntity(ctx, gone, "T-9", T0))
	require.NoError(t, s.RenameEntity(ctx, "T-50", "T-60", T0))
	got, err := s.Get(ctx, before.ID, T0)
	require.NoError(t, err)
	assert.Equal(t, before, got)

	require.NoError(t, s.RenameEntity(ctx, "T-1", gone, T0))
	got, err = s.Get(ctx, before.ID, T0)
	require.NoError(t, err)
	assert.Equal(t, before, got, "the content state can still be free")

	added := own
	added.AddsFace = true
	cs := withOps(t, s, 2, added, patch, relate)
	require.NoError(t, s.RenameEntity(ctx, gone, "T-9", T0))
	got, err = s.Get(ctx, cs.ID, T0)
	require.NoError(t, err)
	assert.Equal(t, entity.Ref{ID: "T-9", Face: draft}, got.Ops[0].Target)
	assert.Equal(t, entity.Ref{ID: "T-9", Face: draft}, got.Ops[1].Target)
	assert.Equal(t, "T-9", got.Ops[2].Relation.To)
}

func testOriginIsAnEarlierCreate(t *testing.T, newStore Factory) {
	t.Helper()
	ctx := context.Background()
	s := newStore(t)
	added := ChosenIDOp(gone)
	added.Target.Face, added.AddsFace = mustFace(t, "draft"), true
	patch := func(face string, origin int) proposals.Op {
		op := PatchOp(gone)
		op.Target.Face, op.Origin = mustFace(t, face), origin
		return op
	}
	relate := RelateOp("T-2", gone)
	relate.Relation.ToOrigin = 1
	cs := openWithOps(t, s, 1, added, patch("draft", 1), relate)
	other := PatchOp("T-9")
	other.Origin = 1
	for name, op := range map[string]proposals.Op{
		"another row": patch("live", 1), "another entity": other, "not a create": patch("draft", 2),
		"itself": patch("draft", len(cs.Ops)+1), "later": patch("draft", len(cs.Ops)+2),
	} {
		_, err := s.Append(ctx, cs.ID, agent, cs.Source, cs.Revision, []proposals.Op{op}, T0)
		require.ErrorIs(t, err, proposals.ErrInvalid, name)
	}
	require.NoError(t, s.EraseEntity(ctx, gone, T0))
	_, err := s.Append(ctx, cs.ID, agent, cs.Source, cs.Revision, []proposals.Op{patch("draft", 1)}, T0)
	require.ErrorIs(t, err, proposals.ErrChanged, "the caller did not know that the create was erased")
}

// testEraseCountsInCaps pins that an erasure frees no room.
func testEraseCountsInCaps(t *testing.T, newStore Factory) {
	t.Helper()
	ctx := context.Background()
	s := newStore(t)
	cs := create(t, s, NewChangeset(agent, 1))
	big := PatchOp(gone)
	big.Body = &proposals.Text{
		Base: strings.Repeat("a", proposals.MaxTextBytes), Proposed: strings.Repeat("b", proposals.MaxTextBytes),
	}
	const fits = proposals.MaxChangesetBytes/(2*proposals.MaxTextBytes) - 1
	for range fits {
		_, err := add(ctx, s, cs.ID, agent, cs.Source, []proposals.Op{big}, T0)
		require.NoError(t, err)
	}
	before, err := s.Usage(ctx, agent, cs.Source, T0)
	require.NoError(t, err)
	require.NoError(t, s.EraseEntity(ctx, gone, T0))
	after, err := s.Usage(ctx, agent, cs.Source, T0)
	require.NoError(t, err)
	assert.Equal(t, before, after)
	big.Target = faceless("T-1")
	_, err = add(ctx, s, cs.ID, agent, cs.Source, []proposals.Op{big, big}, T0)
	require.ErrorIs(t, err, proposals.ErrLimit)
}

// testConcurrentErase races erasures with claims and appends: no op keeps its
// content, whatever came first.
func testConcurrentErase(t *testing.T, newStore Factory) {
	t.Helper()
	s := newStore(t)
	ctx := context.Background()
	open := openWithOps(t, s, 1, erasable(t)["patch"])
	submitted := withOps(t, s, 2, erasable(t)["patch"], erasable(t)["relate to"])
	const rounds = 10
	var wg sync.WaitGroup
	for i := range rounds {
		wg.Go(func() { assert.NoError(t, s.EraseEntity(ctx, gone, T0)) })
		wg.Go(func() {
			_, err := add(ctx, s, open.ID, agent, open.Source, []proposals.Op{PatchOp(fmt.Sprintf("T-%d", i))}, T0)
			assert.NoError(t, err)
		})
		wg.Go(func() {
			c := claim(1)
			c.Token = fmt.Sprintf("%032d", i)
			if _, err := s.ClaimOps(ctx, submitted.ID, c, T0); err == nil {
				assert.NoError(t, s.ReleaseOps(ctx, submitted.ID, c.Token, T0))
			}
		})
	}
	wg.Wait()
	for _, id := range []string{open.ID, submitted.ID} {
		raw := rawOf(t, s, id, T0)
		assert.NotContains(t, raw, secret)
		assert.NotContains(t, raw, gone)
	}
	got, err := s.Get(ctx, open.ID, T0)
	require.NoError(t, err)
	assert.Len(t, got.Ops, rounds+1)
}

// RunErasedAtRest erases an entity from one op of each kind, in a live and in
// an expired changeset, and looks for what is left in all that raw returns: the
// bytes the backend of s keeps.
func RunErasedAtRest(t *testing.T, s proposals.Store, raw func() string) {
	t.Helper()
	ctx := context.Background()
	n := 0
	for _, op := range erasable(t) {
		n++
		openWithOps(t, s, n, op, PatchOp("T-3"))
	}
	short := NewChangeset(agent, n+1)
	short.Expires = T0.Add(time.Minute)
	short = create(t, s, short)
	_, err := add(ctx, s, short.ID, agent, short.Source, []proposals.Op{erasable(t)["patch"]}, T0)
	require.NoError(t, err)
	require.Contains(t, raw(), secret)
	require.Contains(t, raw(), gone)
	require.NoError(t, s.EraseEntity(ctx, gone, T0.Add(time.Hour)))
	assert.NotContains(t, raw(), secret)
	assert.NotContains(t, raw(), gone)
	assert.Contains(t, raw(), "T-3")
}
