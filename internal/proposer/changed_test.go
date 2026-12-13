package proposer_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/principal"
	"github.com/Sourcehaven-BV/rela/internal/proposals"
	"github.com/Sourcehaven-BV/rela/internal/proposer"
)

// purge removes T-1 as an erasure does: the entity, and then every proposal
// that holds its content.
func (f *fixture) purge(t *testing.T) {
	t.Helper()
	ctx := context.Background()
	_, err := f.st.DeleteFamily(ctx, "T-1", true)
	require.NoError(t, err)
	require.NoError(t, f.props.PurgeEntity(ctx, "T-1", f.clock.Now()))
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
						f.props.set(func(h *hooked) { h.afterAppend = change })
					} else {
						change()
					}
					got, err := f.w.Finish(ctx, s, true)
					if recreate && name == "relate" {
						require.True(t, late || err == nil, "it copied nothing of the old row")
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
	got, err := f.w.Finish(ctx, s, true)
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
	t.Run("purged", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t)
		ctx, s, _ := f.open(t)
		f.fill(ctx, t)
		require.NoError(t, f.props.PurgeEntity(ctx, "T-003", t0))
		_, err := f.w.PatchEntity(ctx, "T-003", setTitle("x"))
		var missing lua404
		require.ErrorAs(t, err, &missing, "it does not build on an op that is gone")
		assert.Empty(t, s.Created("T-003"))
		assert.Len(t, s.Created("T-004"), 1)
		assert.Len(t, f.stored(t, s.Changeset()).Ops, 1)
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
			_, err := f.w.Finish(ctx, s, true)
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
			got, err := f.w.Finish(ctx, s, true)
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
		_, err := f.w.Finish(ctx, s, true)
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

// TestSubmit_RateLimitIsRecorded: submit and withdraw share the limit, and the
// first call that meets it is the one that is recorded.
func TestSubmit_RateLimitIsRecorded(t *testing.T) {
	t.Parallel()
	for name, do := range map[string]func(ctx context.Context, f *fixture) error{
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
			require.Len(t, f.denied(), 1)
			assert.Contains(t, f.denied()[0].Summary, "rule_id=rate-limit) attempted propose:"+name)
			assert.Equal(t, "CS-NONE22", f.denied()[0].Subject.ID)
		})
	}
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
