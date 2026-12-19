package proposer_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Sourcehaven-BV/rela/internal/affordances"
	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/entitymanager"
	"github.com/Sourcehaven-BV/rela/internal/principal"
	"github.com/Sourcehaven-BV/rela/internal/proposals"
	"github.com/Sourcehaven-BV/rela/internal/proposer"
	"github.com/Sourcehaven-BV/rela/internal/visibility"
)

// purge removes T-1 as an erasure does: the entity, and then the content that
// the proposals hold of it.
func (f *fixture) purge(t *testing.T) {
	t.Helper()
	ctx := context.Background()
	_, err := f.st.DeleteFamily(ctx, "T-1", true)
	require.NoError(t, err)
	require.NoError(t, eraseEntity(ctx, f.props, "T-1", f.clock.Now()))
}

func (f *fixture) purgeAndRecreate(t *testing.T) {
	t.Helper()
	f.purge(t)
	require.NoError(t, f.st.CreateEntity(context.Background(), &entity.Entity{
		ID: "T-1", Type: "ticket", Content: "second body", Properties: map[string]any{"title": "second title"},
	}))
}

// once returns fn as a hook that does it on the first call only.
func once(fn func()) func() error {
	done := false
	return func() error {
		if !done {
			done = true
			fn()
		}
		return nil
	}
}

// TestFinish_RowPurgedMeanwhile: an erasure finds nothing while the ops are in
// memory, so a run that copied the content must not store it afterwards.
func TestFinish_RowPurgedMeanwhile(t *testing.T) {
	t.Parallel()
	body := "x"
	depends := entity.RelationKey{From: "T-2", Type: "depends-on", To: "T-1"}
	asks := map[string]func(ctx context.Context, f *fixture) error{
		"patch": func(ctx context.Context, f *fixture) error {
			_, err := f.w.PatchEntity(ctx, "T-1", setTitle("x"))
			return err
		},
		"body": func(ctx context.Context, f *fixture) error {
			_, err := f.w.PatchEntity(ctx, "T-1", entity.Patch{Content: &body})
			return err
		},
		"delete": func(ctx context.Context, f *fixture) error {
			_, err := f.w.DeleteEntity(ctx, "T-1", true)
			return err
		},
		"relate": func(ctx context.Context, f *fixture) error {
			_, err := f.w.CreateRelation(ctx, depends, entity.RelationOptions{})
			return err
		},
	}
	for name, ask := range asks {
		for _, recreate := range []bool{false, true} {
			for _, late := range []bool{false, true} {
				t.Run(fmt.Sprintf("%s, recreated %t, after the append %t", name, recreate, late), func(t *testing.T) {
					t.Parallel()
					f := newFixture(t)
					ctx, s, _ := f.run(t)
					require.NoError(t, ask(ctx, f))
					change := func() { f.purge(t) }
					if recreate {
						change = func() { f.purgeAndRecreate(t) }
					}
					if late {
						run := once(change)
						f.props.set(func(h *hooked) { h.afterAppend = func() { _ = run() } })
					} else {
						change()
					}
					got, err := f.w.Finish(ctx, s)
					if recreate {
						require.NoError(t, err, "it takes the new row as its base")
						f.requireNewBase(t, got.ID, late)
						assert.Empty(t, f.denied())
						return
					}
					require.Error(t, err)
					assert.Zero(t, got)
					assert.NotContains(t, err.Error(), "stored")
					f.requireNone(t)
					require.Len(t, f.denied(), 1)
					assert.Equal(t, "proposal", f.denied()[0].Subject.Kind)
				})
			}
		}
	}
}

// requireNewBase checks that the one op of changeset id copied from the second
// T-1, and that nothing of the first one was stored after its erasure.
func (f *fixture) requireNewBase(t *testing.T, id string, late bool) {
	t.Helper()
	cs := f.stored(t, id)
	assert.Equal(t, proposals.StatusSubmitted, cs.Status)
	require.Len(t, cs.Ops, 1)
	after := f.props.appended
	if late {
		require.Len(t, after, 2)
		if cs.Ops[0].Kind == proposals.OpDelete {
			assert.NotEqual(t, after[0][0].BaseVersion, cs.Ops[0].BaseVersion)
		}
		after = after[1:]
	}
	raw, err := json.Marshal([]any{after, cs})
	require.NoError(t, err)
	assert.NotContains(t, string(raw), "stored ", "content of the erased row")
	for _, v := range cs.Ops[0].Values {
		assert.JSONEq(t, `"second title"`, string(v.Base))
	}
	if body := cs.Ops[0].Body; body != nil {
		assert.Equal(t, "second body", body.Base)
	}
}

// TestFinish_RowEditedMeanwhile: an ordinary edit does not end the run. The ops
// are planned again as the script gave them, so the proposal starts from the
// edited row and does not undo the edit.
func TestFinish_RowEditedMeanwhile(t *testing.T) {
	t.Parallel()
	type steps = []map[string]any
	edit := func(t *testing.T, f *fixture) {
		t.Helper()
		_, err := f.mgr.PatchEntity(f.live(t), "T-1", entity.Patch{
			Properties: map[string]any{"title": "edited title"},
			Rows: map[string][]entity.RowOp{"steps": {
				{Op: entity.RowUpdate, Key: "a", Values: map[string]any{"text": "edited step"}},
				{Op: entity.RowInsert, Key: "b", Values: map[string]any{"text": "live step"}},
			}},
		})
		require.NoError(t, err)
	}
	for _, late := range []bool{false, true} {
		t.Run(fmt.Sprintf("after the append %t", late), func(t *testing.T) {
			t.Parallel()
			f := newFixture(t)
			ctx, s, call := f.run(t)
			f.fill(ctx, t)
			for _, text := range []string{"one", "two"} {
				_, err := f.w.PatchEntity(ctx, "T-1", entity.Patch{
					Properties: map[string]any{"title": text},
					Rows: map[string][]entity.RowOp{
						"steps": {{Op: entity.RowInsert, Values: map[string]any{"text": text}}},
					},
				})
				require.NoError(t, err)
			}
			if late {
				run := once(func() { edit(t, f) })
				f.props.set(func(h *hooked) { h.afterAppend = func() { _ = run() } })
			} else {
				edit(t, f)
			}
			got, err := f.w.Finish(ctx, s)
			require.NoError(t, err)
			assert.Empty(t, f.denied())
			cs := f.stored(t, got.ID)
			require.Len(t, cs.Ops, 5)
			for i, r := range call.Receipts() {
				assert.Equal(t, r.Op, cs.Ops[i].Seq)
			}
			proposed := func(op proposals.Op) (title string, rows steps) {
				require.Len(t, op.Values, 2)
				require.NoError(t, json.Unmarshal(op.Values[0].Proposed, &rows))
				require.NoError(t, json.Unmarshal(op.Values[1].Proposed, &title))
				return title, rows
			}
			first, second := cs.Ops[3], cs.Ops[4]
			assert.JSONEq(t, `"edited title"`, string(first.Values[1].Base), "the reviewer sees what is there now")
			assert.Contains(t, string(first.Values[0].Base), "edited step")
			title, rows := proposed(first)
			assert.Equal(t, "one", title)
			require.Len(t, rows, 3)
			assert.Equal(t, "edited step", rows[0]["text"], "the edit stays")
			assert.Equal(t, "live step", rows[1]["text"])
			assert.Equal(t, "one", rows[2]["text"])
			assert.Equal(t, first.Values[0].Proposed, second.Values[0].Base, "the second builds on the first")
			title, after := proposed(second)
			assert.Equal(t, "two", title)
			require.Len(t, after, 4)
			if late {
				require.Len(t, f.props.appended, 2)
				_, before := proposed(f.props.appended[0][3])
				assert.Equal(t, before[1]["key"], rows[2]["key"], "a new row keeps its key")
			}
		})
	}

	t.Run("every time", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t)
		ctx, s, _ := f.run(t)
		_, err := f.w.PatchEntity(ctx, "T-1", setTitle("x"))
		require.NoError(t, err)
		edits := 0
		f.props.set(func(h *hooked) {
			h.afterAppend = func() {
				edits++
				_, editErr := f.mgr.PatchEntity(f.live(t), "T-1", setTitle(fmt.Sprint("edit ", edits)))
				assert.NoError(t, editErr)
			}
		})
		_, err = f.w.Finish(ctx, s)
		require.ErrorContains(t, err, "in the meantime")
		assert.Equal(t, 3, edits, "it tries a few times")
		f.requireNone(t)
		require.Len(t, f.denied(), 1)
		assert.Contains(t, f.denied()[0].Summary, "rule_id=changed)")
	})
}

// TestFinish_RelationsAppeared: a delete that takes no relations is refused once
// it would.
func TestFinish_RelationsAppeared(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	require.NoError(t, f.st.DeleteRelation(context.Background(),
		entity.RelationKey{From: "T-1", Type: "depends-on", To: "T-2"}))
	ctx, s, _ := f.run(t)
	_, err := f.w.DeleteEntity(ctx, "T-2", false)
	require.NoError(t, err)
	_, err = f.st.CreateRelation(ctx, entity.RelationKey{From: "T-1", Type: "depends-on", To: "T-2"}, nil)
	require.NoError(t, err)
	_, err = f.w.Finish(ctx, s)
	require.ErrorIs(t, err, entity.ErrHasRelations)
	f.requireNone(t)
}

// TestFinish_ChecksAgain: the second check passes what did not change.
func TestFinish_ChecksAgain(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	ctx, s, _ := f.run(t)
	f.fill(ctx, t)
	body := "new body"
	for range 2 {
		_, err := f.w.PatchEntity(ctx, "T-1", entity.Patch{
			Properties: map[string]any{"title": "x"}, Content: &body,
			Rows: map[string][]entity.RowOp{"steps": {{Op: entity.RowInsert, Values: map[string]any{"text": "mine"}}}},
		})
		require.NoError(t, err)
	}
	_, err := f.w.CreateRelation(ctx, entity.RelationKey{From: "T-003", Type: "depends-on", To: "T-1"},
		entity.RelationOptions{Properties: map[string]any{"why": "y"}})
	require.NoError(t, err)
	require.NoError(t, f.w.DeleteRelation(ctx, entity.RelationKey{From: "T-1", Type: "depends-on", To: "T-2"}))
	_, err = f.w.DeleteEntityFace(ctx, "P-1", "draft", true)
	require.NoError(t, err)
	other, err := f.st.GetEntity(ctx, entity.Ref{ID: "T-1"})
	require.NoError(t, err)
	other.Properties["points"] = 9
	require.NoError(t, f.st.UpdateEntity(ctx, other), "a property that no op touches")
	got, err := f.w.Finish(ctx, s)
	require.NoError(t, err)
	assert.Equal(t, 8, got.Changes)
	assert.Empty(t, f.denied())
}

// TestWriter_RowPurgedMeanwhile: the same for an op that is stored at once.
func TestWriter_RowPurgedMeanwhile(t *testing.T) {
	t.Parallel()
	for _, late := range []bool{false, true} {
		hook := func(f *fixture, change func()) {
			f.props.set(func(h *hooked) {
				if late {
					run := once(change)
					h.afterAppend = func() { _ = run() }
				} else {
					h.onAppend = once(change)
				}
			})
		}
		t.Run(fmt.Sprintf("gone, after the append %t", late), func(t *testing.T) {
			t.Parallel()
			f := newFixture(t)
			ctx, s, call := f.open(t)
			_, err := f.w.PatchEntity(ctx, "T-2", setTitle("first"))
			require.NoError(t, err)
			hook(f, func() { f.purge(t) })
			_, err = f.w.PatchEntity(ctx, "T-1", setTitle("x"))
			var missing lua404
			require.ErrorAs(t, err, &missing)
			assert.Len(t, call.Receipts(), 1)
			cs := f.stored(t, s.Changeset())
			require.Len(t, cs.Ops, 1)
			assert.Equal(t, "T-2", cs.Ops[0].Target.ID)
			_, err = f.w.PatchEntity(ctx, "T-2", setTitle("second"))
			require.NoError(t, err, "the session goes on")
		})
		t.Run(fmt.Sprintf("recreated, after the append %t", late), func(t *testing.T) {
			t.Parallel()
			f := newFixture(t)
			ctx, s, _ := f.open(t)
			hook(f, func() { f.purgeAndRecreate(t) })
			body := "x"
			_, err := f.w.PatchEntity(ctx, "T-1", entity.Patch{Properties: map[string]any{"title": "x"}, Content: &body})
			require.NoError(t, err, "it is planned again")
			cs := f.stored(t, s.Changeset())
			require.Len(t, cs.Ops, 1)
			assert.JSONEq(t, `"second title"`, string(cs.Ops[0].Values[0].Base))
			assert.Equal(t, "second body", cs.Ops[0].Body.Base)
		})
	}
}

// TestWriter_OtherOpChanged: a session notices that someone else changed an op
// that is not the last one, and goes on from what is stored.
func TestWriter_OtherOpChanged(t *testing.T) {
	t.Parallel()
	t.Run("erased and made again", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t)
		ctx, s, _ := f.open(t)
		_, err := f.w.PatchEntity(ctx, "T-1", setTitle("old proposal"))
		require.NoError(t, err)
		f.purgeAndRecreate(t)
		_, err = f.w.PatchEntity(ctx, "T-1", setTitle("x"))
		require.NoError(t, err)
		ops := f.stored(t, s.Changeset()).Ops
		last := ops[len(ops)-1]
		assert.JSONEq(t, `"second title"`, string(last.Values[0].Base), "it does not build on an op that was erased")
	})
	t.Run("erased delete", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t)
		ctx, s, _ := f.open(t)
		_, err := f.w.DeleteEntity(ctx, "T-1", true)
		require.NoError(t, err)
		f.purgeAndRecreate(t)
		again, err := f.w.OpenChangeset(ctx, source, s.Changeset())
		require.NoError(t, err)
		other, err := f.w.OpenChangeset(ctx, source, "")
		require.NoError(t, err)
		on, _ := proposer.WithSession(ctx, other)
		for range 3 {
			_, err = f.w.PatchEntity(on, "T-2", setTitle("y"))
			require.NoError(t, err)
		}
		require.NoError(t, s.Refresh(other), "another changeset changes nothing")
		_, err = f.w.PatchEntity(ctx, "T-1", setTitle("x"))
		require.ErrorContains(t, err, "deletes T-1")
		require.NoError(t, s.Refresh(again))
		_, err = f.w.PatchEntity(ctx, "T-1", setTitle("x"))
		require.NoError(t, err, "the session no longer has the delete")
	})
	t.Run("renamed", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t)
		ctx, s, _ := f.open(t)
		_, err := f.w.PatchEntity(ctx, "T-1", entity.Patch{
			Rows: map[string][]entity.RowOp{"steps": {{Op: entity.RowRemove, Key: "a"}}},
		})
		require.NoError(t, err)
		_, err = f.w.PatchEntity(ctx, "T-2", setTitle("x"))
		require.NoError(t, err)
		_, err = f.st.RenameFamily(ctx, "T-1", "T-9")
		require.NoError(t, err)
		require.NoError(t, f.props.RenameEntity(ctx, "T-1", "T-9", t0))
		_, err = f.w.PatchEntity(ctx, "T-2", setTitle("y"))
		require.NoError(t, err)
		row := &entity.Entity{ID: "T-9", Type: "ticket", Properties: map[string]any{"steps": []any{"one"}}}
		assert.Empty(t, s.Overlay(row).Properties["steps"])
		row.Properties = map[string]any{}
		assert.NotContains(t, s.Overlay(row).Properties, "steps", "it still knows that the value was derived")
	})
}

// TestFinish_CleansUpAfterItsTime: the time of the work being up does not stop
// the cleanup, and a run that was submitted after all succeeded.
func TestFinish_CleansUpAfterItsTime(t *testing.T) {
	t.Parallel()
	slow := func() error {
		time.Sleep(time.Hour)
		return context.DeadlineExceeded
	}
	t.Run("removed", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t)
		ctx, s, _ := f.run(t)
		f.fill(ctx, t)
		f.props.set(func(h *hooked) { h.onTransition = slow })
		synctest.Test(t, func(t *testing.T) {
			_, err := f.w.Finish(ctx, s)
			require.ErrorIs(t, err, context.DeadlineExceeded)
		})
		f.requireNone(t)
	})
	t.Run("submitted", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t)
		ctx, s, _ := f.run(t)
		f.fill(ctx, t)
		f.props.set(func(h *hooked) {
			h.lostAnswer = context.DeadlineExceeded
			h.beforeLost = func() { time.Sleep(time.Hour) }
		})
		synctest.Test(t, func(t *testing.T) {
			got, err := f.w.Finish(ctx, s)
			require.NoError(t, err)
			assert.Equal(t, proposals.StatusSubmitted, got.Status)
		})
	})
}

// TestWriter_RecordsEveryRefusal: a refusal of the proposal store is recorded
// once, and a failure of the server is not a refusal.
func TestWriter_RecordsEveryRefusal(t *testing.T) {
	t.Parallel()
	patch := func(ctx context.Context, f *fixture) error {
		_, err := f.w.PatchEntity(ctx, "T-1", setTitle("x"))
		return err
	}
	hook := func(err error) func(f *fixture, s *proposer.Session) {
		return func(f *fixture, _ *proposer.Session) {
			f.props.set(func(h *hooked) { h.onAppend = func() error { return err } })
		}
	}
	for name, tc := range map[string]struct {
		hook func(f *fixture, s *proposer.Session)
		want string
	}{
		"closed": {func(f *fixture, s *proposer.Session) {
			_, err := f.props.Transition(context.Background(), s.Changeset(), f.stored(t, s.Changeset()).Proposer,
				[]proposals.Status{proposals.StatusOpen}, proposals.StatusSubmitted, t0.Add(time.Hour), t0)
			require.NoError(t, err)
		}, "closed"},
		"cap":     {hook(proposals.ErrLimit), "limit"},
		"full":    {hook(proposals.ErrFull), "store-full"},
		"retries": {hook(proposals.ErrChanged), "busy"},
		"failure": {hook(errors.New("broken")), ""},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newFixture(t)
			ctx, s, _ := f.open(t)
			require.NoError(t, patch(ctx, f))
			tc.hook(f, s)
			require.Error(t, patch(ctx, f))
			if tc.want == "" {
				assert.Empty(t, f.denied())
				return
			}
			require.Len(t, f.denied(), 1)
			assert.Contains(t, f.denied()[0].Summary, "rule_id="+tc.want+")")
			assert.Equal(t, "T-1", f.denied()[0].Subject.ID)
		})
	}
	t.Run("run", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t)
		ctx, s, _ := f.run(t)
		require.NoError(t, patch(ctx, f))
		hook(proposals.ErrLimit)(f, s)
		_, err := f.w.Finish(ctx, s)
		require.ErrorIs(t, err, proposals.ErrLimit)
		require.Len(t, f.denied(), 1)
		assert.Equal(t, s.Changeset(), f.denied()[0].Subject.ID)
		assert.Contains(t, f.denied()[0].Summary, "rule_id=limit) attempted propose:run")
	})
}

// TestWriter_AuditIsBounded: a caller can neither write long texts to the audit
// log, nor many records without a session.
func TestWriter_AuditIsBounded(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	ctx, _, _ := f.open(t)
	long := strings.Repeat("x", 100_000)
	face := entity.Face(long)
	longID := strings.Repeat("y", 100_000)
	asks := map[string]func(ctx context.Context) error{
		"type": func(ctx context.Context) error {
			_, err := f.w.CreateEntity(ctx, &entity.Entity{Type: long}, entity.CreateOptions{})
			return err
		},
		"face": func(ctx context.Context) error {
			_, err := f.w.DeleteEntityFace(ctx, "P-1", face, true)
			return err
		},
		"id": func(ctx context.Context) error {
			_, err := f.w.DeleteEntity(ctx, longID, true)
			return err
		},
		"relation type": func(ctx context.Context) error {
			return f.w.DeleteRelation(ctx, entity.RelationKey{From: "T-1", Type: long, To: "T-2"})
		},
		"relation": func(ctx context.Context) error {
			return f.w.DeleteRelation(ctx, entity.RelationKey{From: longID, FromFace: face, Type: "depends-on", To: longID})
		},
		"property": func(ctx context.Context) error {
			_, err := f.w.PatchEntity(ctx, "T-1", entity.Patch{MetaUnset: []string{long}})
			return err
		},
	}
	for name, ask := range asks {
		err := ask(ctx)
		require.ErrorContains(t, err, "too long", name)
		assert.Less(t, len(err.Error()), 500, name)
		require.ErrorIs(t, ask(f.alice(t)), proposer.ErrNoSession)
	}
	require.Len(t, f.denied(), 2*len(asks))
	for _, r := range f.denied() {
		sub := r.Subject
		for _, label := range []string{sub.Type, sub.Face, sub.RelationType, sub.FromFace, sub.ID, sub.FromID, sub.ToID} {
			assert.Less(t, len(label), 600)
		}
		for _, label := range []string{sub.Type, sub.Face, sub.RelationType, sub.FromFace} {
			assert.LessOrEqual(t, len([]rune(label)), proposals.MaxLabelRunes)
		}
	}

	before := len(f.denied())
	for range 200 {
		require.ErrorIs(t, asks["property"](f.alice(t)), proposer.ErrNoSession)
	}
	assert.Less(t, len(f.denied())-before, 20)
	before = len(f.denied())
	bob := f.as(t, principal.Principal{User: "bob", Tool: principal.ToolMCP})
	require.ErrorIs(t, asks["property"](bob), proposer.ErrNoSession)
	assert.Len(t, f.denied(), before+1, "another user is still recorded")
}

// TestSubmit_RateLimitIsRecorded: open, submit and withdraw share the limit,
// and the first call that meets it is recorded. So are the refusals before it,
// up to their own limit.
func TestSubmit_RateLimitIsRecorded(t *testing.T) {
	t.Parallel()
	for name, do := range map[string]func(ctx context.Context, f *fixture) error{
		"open": func(ctx context.Context, f *fixture) error {
			_, err := f.w.OpenChangeset(ctx, source, "CS-NONE22")
			return err
		},
		"submit": func(ctx context.Context, f *fixture) error {
			_, err := f.w.Submit(ctx, source, "CS-NONE22")
			return err
		},
		"withdraw": func(ctx context.Context, f *fixture) error { return f.w.Withdraw(ctx, source, "CS-NONE22") },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newFixture(t)
			ctx := f.alice(t)
			for range 300 {
				require.ErrorIs(t, do(ctx, f), proposals.ErrNotFound)
			}
			for range 3 {
				require.ErrorContains(t, do(ctx, f), "too many")
			}
			const recorded = 20
			require.Len(t, f.denied(), recorded+1)
			for i, r := range f.denied() {
				want := "rule_id=not-found) attempted propose:" + name
				if i == recorded {
					want = "rule_id=rate-limit) attempted propose:" + name
				}
				assert.Contains(t, r.Summary, want)
				assert.Equal(t, "CS-NONE22", r.Subject.ID)
			}
		})
	}
}

// TestWriter_RecordsChangesetRefusals: a refusal of a call about a whole
// changeset is recorded once.
func TestWriter_RecordsChangesetRefusals(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	ctx, s, _ := f.open(t)
	_, err := f.w.PatchEntity(ctx, "T-1", setTitle("x"))
	require.NoError(t, err)
	id, owner := s.Changeset(), f.stored(t, s.Changeset()).Proposer
	_, err = f.props.RemoveLast(ctx, id, owner, source, f.stored(t, id).Revision, 1, t0)
	require.NoError(t, err)
	seen := 0
	expect := func(err error, want string) {
		t.Helper()
		require.Error(t, err)
		seen++
		require.Len(t, f.denied(), seen)
		assert.Contains(t, f.denied()[seen-1].Summary, want)
		assert.Equal(t, id, f.denied()[seen-1].Subject.ID)
	}
	_, err = f.w.Submit(ctx, source, id)
	expect(err, "rule_id=empty) attempted propose:submit")
	_, err = f.w.PatchEntity(ctx, "T-1", setTitle("x"))
	require.NoError(t, err)
	_, err = f.w.Submit(ctx, source, id)
	require.NoError(t, err)
	_, err = f.w.Submit(ctx, source, id)
	expect(err, "rule_id=closed) attempted propose:submit")
	_, err = f.w.OpenChangeset(ctx, source, id)
	expect(err, "rule_id=closed) attempted propose:open")
	require.NoError(t, f.w.Withdraw(ctx, source, id))
	expect(f.w.Withdraw(ctx, source, id), "rule_id=closed) attempted propose:withdraw")
}

// refusingPlanner refuses every op with err.
type refusingPlanner struct{ err error }

func (refusingPlanner) Readable(context.Context, []entity.Ref) (map[entity.Ref]bool, error) {
	return map[entity.Ref]bool{}, nil
}

func (p refusingPlanner) Plan(
	context.Context, []entitymanager.ChangeOp, entitymanager.ChangeOp,
) (entitymanager.PlannedOp, error) {
	return entitymanager.PlannedOp{}, p.err
}

// TestWriter_RecordsTheField: the record of a refused field names the rule and
// the field, as that of a live write does.
func TestWriter_RecordsTheField(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	refusal := &affordances.FieldWriteError{
		Rule: affordances.RuleFieldReadOnly, Path: "title", Reason: "field is read-only", Attribution: "role agent",
	}
	f.deps.Planner = refusingPlanner{err: refusal}
	w, err := proposer.New(f.deps)
	require.NoError(t, err)
	ctx, _, _ := f.open(t)
	_, err = w.PatchEntity(ctx, "T-1", setTitle("x"))
	require.ErrorIs(t, err, refusal)
	require.Len(t, f.denied(), 1)
	assert.Equal(t, refusal.AuditSummary()+" attempted propose:patch", f.denied()[0].Summary)
	assert.Contains(t, f.denied()[0].Summary, "rule_kind=affordance rule_id="+refusal.RuleID())
}

// TestWriter_OtherSource: a changeset that came in through another transport
// does not exist for this one.
func TestWriter_OtherSource(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	ctx, s, _ := f.open(t)
	_, err := f.w.PatchEntity(ctx, "T-1", setTitle("x"))
	require.NoError(t, err)
	const other = "mcp-stdio"
	id := s.Changeset()
	_, err = f.w.OpenChangeset(ctx, other, id)
	require.ErrorIs(t, err, proposals.ErrNotFound)
	_, err = f.w.Submit(ctx, other, id)
	require.ErrorIs(t, err, proposals.ErrNotFound)
	require.ErrorIs(t, f.w.Withdraw(ctx, other, id), proposals.ErrNotFound)
	_, _, err = f.w.Describe(ctx, f.rows(t, policyYAML), other, id)
	require.ErrorIs(t, err, proposals.ErrNotFound)
	found, _, err := f.w.List(ctx, other, "")
	require.NoError(t, err)
	assert.Empty(t, found)
	found, _, err = f.w.List(ctx, source, "")
	require.NoError(t, err)
	assert.Len(t, found, 1)
	assert.Equal(t, proposals.StatusOpen, f.stored(t, id).Status)
}

// TestDescribe_HidesWhatTheCallerCannotRead: an entity that the caller can no
// longer read looks like one that is gone, also after a rename.
func TestDescribe_HidesWhatTheCallerCannotRead(t *testing.T) {
	t.Parallel()
	setup := func(t *testing.T) (context.Context, *fixture, string) {
		t.Helper()
		f := newFixture(t)
		ctx, s, _ := f.open(t)
		_, err := f.w.CreateEntity(ctx, ticket("mine"), entity.CreateOptions{})
		require.NoError(t, err)
		_, err = f.w.PatchEntity(ctx, "T-1", setTitle("x"))
		require.NoError(t, err)
		_, err = f.w.CreateRelation(ctx, entity.RelationKey{From: "T-003", Type: "depends-on", To: "T-1"},
			entity.RelationOptions{})
		require.NoError(t, err)
		_, err = f.w.PatchEntity(ctx, "P-1@draft", setTitle("x"))
		require.NoError(t, err)
		return ctx, f, s.Changeset()
	}
	describe := func(t *testing.T, ctx context.Context, f *fixture, policy, id string) []proposer.Change {
		t.Helper()
		_, changes, err := f.w.Describe(ctx, f.rows(t, policy), source, id)
		require.NoError(t, err)
		return changes
	}
	const gone = "(not available)"
	want := []proposer.Change{
		{Op: 1, Kind: "create", Type: "ticket", Target: "T-003", PropertyNames: []string{"title"}, State: proposals.OpPending},
		{Op: 2, Kind: "patch", Type: "ticket", Target: "T-1", PropertyNames: []string{"title"}, State: proposals.OpPending},
		{Op: 3, Kind: "relate", Type: "depends-on", Target: "T-003 depends-on T-1", State: proposals.OpPending},
		{Op: 4, Kind: "patch", Type: "page", Target: "P-1@draft", PropertyNames: []string{"title"}, State: proposals.OpPending},
	}
	hidden := slices.Clone(want)
	hidden[1].Target, hidden[1].State = gone, ""
	hidden[2].Target, hidden[2].State = "T-003 depends-on "+gone, ""

	t.Run("not readable", func(t *testing.T) {
		t.Parallel()
		ctx, f, id := setup(t)
		assert.Equal(t, want, describe(t, ctx, f, policyYAML, id))
		assert.Equal(t, hidden, describe(t, ctx, f, noTickets, id))
		_, err := f.st.RenameFamily(ctx, "T-1", "T-9")
		require.NoError(t, err)
		require.NoError(t, f.props.RenameEntity(ctx, "T-1", "T-9", t0))
		assert.Equal(t, hidden, describe(t, ctx, f, noTickets, id), "a rename does not show")
	})
	t.Run("deleted", func(t *testing.T) {
		t.Parallel()
		ctx, f, id := setup(t)
		_, err := f.st.DeleteFamily(ctx, "T-1", true)
		require.NoError(t, err)
		require.NoError(t, eraseEntity(ctx, f.props, "T-1", t0))
		assert.Equal(t, hidden, describe(t, ctx, f, policyYAML, id))
	})
	t.Run("a new entity with a face", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t)
		ctx, s, _ := f.open(t)
		_, err := f.w.CreateEntity(ctx, &entity.Entity{Type: "page", Properties: map[string]any{"title": "x"}},
			entity.CreateOptions{ID: "P-7", Face: "draft"})
		require.NoError(t, err)
		got := describe(t, ctx, f, strings.Replace(noTickets, "page", "ticket", 1), s.Changeset())
		assert.Equal(t, "P-7@draft", got[0].Target, "the caller chose it")
		assert.Equal(t, proposals.OpPending, got[0].State)
	})
	t.Run("a new face of a renamed entity", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t)
		_, err := f.st.DeleteFace(context.Background(), entity.Ref{ID: "P-1", Face: "published"})
		require.NoError(t, err)
		ctx, s, _ := f.open(t)
		_, err = f.w.CreateEntity(ctx, &entity.Entity{Type: "page", Properties: map[string]any{"title": "x"}},
			entity.CreateOptions{ID: "P-1", Face: "published"})
		require.NoError(t, err)
		_, err = f.st.RenameFamily(ctx, "P-1", "P-9")
		require.NoError(t, err)
		require.NoError(t, f.props.RenameEntity(ctx, "P-1", "P-9", t0))
		nothing := strings.Replace(noTickets, "page", "ticket", 1)
		got := describe(t, ctx, f, nothing, s.Changeset())
		assert.Equal(t, gone, got[0].Target)
		assert.Empty(t, got[0].State)
	})
	t.Run("the store fails", func(t *testing.T) {
		t.Parallel()
		ctx, f, id := setup(t)
		_, _, err := f.w.Describe(ctx, brokenRows{}, source, id)
		require.ErrorContains(t, err, "could not be read")
		assert.NotContains(t, err.Error(), "connection")
		_, _, err = f.w.Describe(ctx, nil, source, id)
		require.Error(t, err)
	})
}

type brokenRows struct{}

func (brokenRows) ResolveHeadersErr(
	context.Context, []entity.Ref,
) (map[entity.Ref]visibility.ResolvedHeader, error) {
	return nil, errors.New("connection reset")
}

// TestWriter_RefusesInvalidUTF8: the JSON encoder would replace it, and the
// proposal would hold another text than the caller gave.
func TestWriter_RefusesInvalidUTF8(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	ctx, _, call := f.open(t)
	const bad = "a\xffb"
	body := bad
	for name, p := range map[string]entity.Patch{
		"value":    setTitle(bad),
		"nested":   {Properties: map[string]any{"title": map[string]any{"a": []any{"b", []string{bad}}}}},
		"key":      {Properties: map[string]any{"title": map[string]any{bad: 1}}},
		"property": {Properties: map[string]any{bad: 1}},
		"unset":    {MetaUnset: []string{bad}},
		"body":     {Content: &body},
		"row": {Rows: map[string][]entity.RowOp{
			"steps": {{Op: entity.RowInsert, Values: map[string]any{"text": bad}}},
		}},
	} {
		_, err := f.w.PatchEntity(ctx, "T-1", p)
		require.ErrorContains(t, err, "valid UTF-8", name)
	}
	_, err := f.w.PatchEntity(ctx, "T-1", entity.Patch{Content: &body})
	require.ErrorContains(t, err, "the body cannot be proposed", "it is refused before it is planned")
	_, err = f.w.CreateEntity(ctx, &entity.Entity{Type: "page"}, entity.CreateOptions{ID: bad, Face: "draft"})
	require.ErrorContains(t, err, "valid UTF-8")
	assert.Empty(t, call.Receipts())
	f.requireNone(t)

	_, err = f.w.OpenChangeset(f.as(t, principal.Principal{User: bad, Tool: principal.ToolMCP}), source, "")
	require.ErrorContains(t, err, "valid UTF-8")
}

// eraseEntity erases the whole entity id from props, as the hook does after a
// delete.
func eraseEntity(ctx context.Context, props proposals.Store, id string, now time.Time) error {
	_, err := props.EraseEntity(ctx, entity.Ref{ID: id}, now)
	return err
}
