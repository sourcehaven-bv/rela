package entitymanager_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Sourcehaven-BV/rela/internal/acl"
	"github.com/Sourcehaven-BV/rela/internal/audit"
	"github.com/Sourcehaven-BV/rela/internal/canonical"
	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/entitymanager"
	"github.com/Sourcehaven-BV/rela/internal/store"
	"github.com/Sourcehaven-BV/rela/internal/writemode"
)

// livePatch writes props and body to T-1 live as alice, as another writer
// after the plan.
func (f *applyFixture) livePatch(t *testing.T, props map[string]any, body *string) {
	t.Helper()
	f.as(t, "alice", writemode.Live)
	_, err := f.mgr.PatchEntity(f.ctx, "T-1", entity.Patch{Properties: props, Content: body})
	require.NoError(t, err)
}

func (f *applyFixture) check(t *testing.T, ops []entitymanager.ApplyOp) []entitymanager.OpCheck {
	t.Helper()
	got, err := f.cs.Check(f.ctx, ops)
	require.NoError(t, err)
	return got
}

// states returns the outcome of each op, and the state of each property and of
// the body, as "op:outcome" and "op.name:state".
func states(checks []entitymanager.OpCheck) []string {
	var out []string
	for _, c := range checks {
		out = append(out, string(rune('0'+c.Seq))+":"+string(c.Outcome))
		for _, r := range c.Rows {
			for _, p := range r.Properties {
				out = append(out, string(rune('0'+c.Seq))+"."+p.Property+":"+string(p.State))
			}
			if r.Body != nil {
				parts := []string{string(rune('0'+c.Seq)) + ".body:" + string(r.Body.State)}
				for _, h := range r.Body.Hunks {
					parts = append(parts, string(h))
				}
				out = append(out, strings.Join(parts, " "))
			}
		}
	}
	return out
}

func TestCheck_States(t *testing.T) {
	const base = "- one\n- two\n- three\n- four\n- five"
	for _, tc := range []struct {
		name   string
		ops    []entitymanager.ChangeOp
		before func(t *testing.T, f *applyFixture)
		edit   func(ops []entitymanager.ApplyOp)
		want   []string
		// reformats marks a case that a store which reformats the body
		// cannot keep.
		reformats bool
	}{
		{name: "applies", ops: []entitymanager.ChangeOp{patchOp("T-1", set("title", "b"))},
			want: []string{"1:applies", "1.title:applies"}},
		{name: "already", ops: []entitymanager.ChangeOp{patchOp("T-1", set("title", "b"))},
			before: func(t *testing.T, f *applyFixture) { t.Helper(); f.livePatch(t, set("title", "b"), nil) },
			want:   []string{"1:already", "1.title:already"}},
		{name: "conflict on one property", ops: []entitymanager.ChangeOp{patchOp("T-1", set("title", "b", "lane", "x"))},
			before: func(t *testing.T, f *applyFixture) { t.Helper(); f.livePatch(t, set("title", "z"), nil) },
			want:   []string{"1:conflict", "1.lane:applies", "1.title:conflict"}},
		{name: "chain", ops: []entitymanager.ChangeOp{
			patchOp("T-1", set("title", "b")), patchOp("T-1", set("title", "c"))},
			want: []string{"1:applies", "1.title:applies", "2:applies", "2.title:applies"}},
		{name: "chain with a left-out op", ops: []entitymanager.ChangeOp{
			patchOp("T-1", set("title", "b")), patchOp("T-1", set("title", "c"))},
			edit: func(ops []entitymanager.ApplyOp) { ops[0].State = entitymanager.ChangeOther },
			want: []string{"2:conflict", "2.title:conflict"}},
		{name: "hunks relocate", ops: []entitymanager.ChangeOp{withText(patchOp("T-1", nil),
			"- ONE\n- two\n- three\n- four\n- five")},
			before: func(t *testing.T, f *applyFixture) {
				t.Helper()
				f.livePatch(t, nil, new("- one\n- two\n- three\n- four\n- FIVE"))
			},
			want: []string{"1:applies", "1.body:applies applies"}},
		{name: "hunks conflict", ops: []entitymanager.ChangeOp{withText(patchOp("T-1", nil),
			"- ONE\n- two\n- three\n- four\n- Five")},
			before: func(t *testing.T, f *applyFixture) {
				t.Helper()
				f.livePatch(t, nil, new("- one\n- two\n- three\n- four\n- FIVE"))
			},
			want: []string{"1:conflict", "1.body:conflict applies conflict"}},
		{name: "line endings differ", ops: []entitymanager.ChangeOp{withText(patchOp("T-1", nil),
			"- ONE\n- two\n- three\n- four\n- five")},
			before: func(t *testing.T, f *applyFixture) {
				t.Helper()
				f.livePatch(t, nil, new("- one\r\n- two\r\n- three\r\n- four\r\n- five\r\n"))
			},
			want: []string{"1:conflict", "1.body:conflict"}, reformats: true},
		{name: "relation and create", ops: []entitymanager.ChangeOp{createTicket("n"), relateOp("T-1", "in_project", "P-1")},
			want: []string{"1:applies", "2:applies"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			eachBackend(t, func(t *testing.T, f *applyFixture) {
				t.Helper()
				if tc.reformats {
					skipReformatting(t)
				}
				f.livePatch(t, nil, new(base))
				ops := f.propose(t, tc.ops...)
				if tc.edit != nil {
					tc.edit(ops)
				}
				if tc.before != nil {
					tc.before(t, f)
				}
				assert.Equal(t, tc.want, states(f.check(t, ops)))
			})
		})
	}
}

// skipReformatting skips the fsstore subtest of [eachBackend]: fsstore
// stores the body as formatted markdown with LF line endings.
func skipReformatting(t *testing.T) {
	t.Helper()
	if strings.HasSuffix(t.Name(), "/fsstore") {
		t.Skip("fsstore normalizes the line endings of a body")
	}
}

// TestCheck_Masked pins that a property or body the reviewer cannot read is a
// conflict whatever its value, so an edit followed by a Check tests no guess.
func TestCheck_Masked(t *testing.T) {
	t.Run("hidden value equal to the edited proposed one", func(t *testing.T) {
		eachBackend(t, func(t *testing.T, f *applyFixture) {
			t.Helper()
			f.livePatch(t, set("hidden", "secret"), nil)
			ops := f.propose(t, patchOp("T-1", set("hidden", "guess", "title", "b")))
			ops[0].Values["hidden"], ops[0].EditedBy = "secret", "alice"
			f.fields.hidden = map[string]bool{"hidden": true}
			assert.Equal(t, []string{"1:conflict", "1.hidden:conflict", "1.title:applies"}, states(f.check(t, ops)))
			ops[0].Values["hidden"] = "other"
			assert.Equal(t, []string{"1:conflict", "1.hidden:conflict", "1.title:applies"}, states(f.check(t, ops)))
		})
	})
	t.Run("an op on hidden properties only is never already", func(t *testing.T) {
		eachBackend(t, func(t *testing.T, f *applyFixture) {
			t.Helper()
			ops := f.propose(t, patchOp("T-1", set("hidden", "x")))
			f.livePatch(t, set("hidden", "x"), nil)
			f.fields.hidden = map[string]bool{"hidden": true}
			assert.Equal(t, []string{"1:conflict", "1.hidden:conflict"}, states(f.check(t, ops)))
			_, err := f.apply(ops)
			requireConflict(t, err, "hidden")
		})
	})
	t.Run("hidden body", func(t *testing.T) {
		eachBackend(t, func(t *testing.T, f *applyFixture) {
			t.Helper()
			ops := f.propose(t, withText(patchOp("T-1", nil), "new"))
			f.fields.hidden = map[string]bool{"_content": true}
			assert.Equal(t, []string{"1:conflict", "1.body:conflict"}, states(f.check(t, ops)))
		})
	})
	t.Run("a gate refusal is a conflict of that property only", func(t *testing.T) {
		eachBackend(t, func(t *testing.T, f *applyFixture) {
			t.Helper()
			ops := f.propose(t, patchOp("T-1", set("code", "Z", "title", "b")))
			f.fields.denied["code"] = true
			assert.Equal(t, []string{"1:conflict", "1.code:conflict", "1.title:applies"}, states(f.check(t, ops)))
		})
	})
}

// TestCheck_WritesNothing pins that Check is a report: no write, no audit
// record, also for a refusal.
func TestCheck_WritesNothing(t *testing.T) {
	eachBackend(t, func(t *testing.T, f *applyFixture) {
		t.Helper()
		ops := f.propose(t, patchOp("T-1", set("code", "Z", "title", "b")), createTicket("n"),
			relateOp("T-1", "in_project", "P-1"), deleteOp(row("T-3")))
		f.fields.denied["code"] = true
		before := len(f.aud.Records())
		f.check(t, ops)
		f.as(t, "bob", writemode.Live)
		f.check(t, ops)
		assert.Len(t, f.aud.Records(), before, "Check records nothing")
		assert.Equal(t, "One", f.get(t, row("T-1")).Properties["title"])
		assert.False(t, f.hasEdge("T-1", "in_project", "P-1"))
		assert.False(t, f.gone("T-3"))
		assert.Zero(t, f.hooks.calls.Load())
	})
}

func TestCheck_RefusesProposalMode(t *testing.T) {
	eachBackend(t, func(t *testing.T, f *applyFixture) {
		t.Helper()
		ops := f.propose(t, patchOp("T-1", set("title", "b")))
		f.as(t, "alice", writemode.Propose)
		_, err := f.cs.Check(f.ctx, ops)
		requireForbidden(t, err)
		_, err = f.cs.CheckResolution(f.ctx, row("T-1"), "title", "x")
		requireForbidden(t, err)
	})
}

// TestCheck_NoRawVersion pins that Check and CheckResolution hand out the
// caller-view validator only, never the raw version.
func TestCheck_NoRawVersion(t *testing.T) {
	eachBackend(t, func(t *testing.T, f *applyFixture) {
		t.Helper()
		f.livePatch(t, set("hidden", "secret"), nil)
		ops := f.propose(t, patchOp("T-1", set("title", "b")))
		f.fields.hidden = map[string]bool{"hidden": true}
		got := f.check(t, ops)
		stored := f.get(t, row("T-1"))
		raw := string(store.VersionOf(stored))
		version := got[0].Rows[0].Version
		assert.Equal(t, canonical.EntityETag(stored, map[string]struct{}{"hidden": {}}, nil), version)
		out, err := json.Marshal(got)
		require.NoError(t, err)
		assert.NotContains(t, string(out), raw)

		stored.Properties["hidden"] = "guess"
		assert.Equal(t, version, canonical.EntityETag(stored, map[string]struct{}{"hidden": {}}, nil),
			"the validator does not depend on the hidden value")

		resolved, err := f.cs.CheckResolution(f.ctx, row("T-1"), "title", version)
		require.NoError(t, err)
		assert.Equal(t, raw, resolved, "the raw version is for the store only")
		title := entitymanager.Conflict{Property: "title"}
		out, err = json.Marshal(entitymanager.Resolution{Conflict: title, Version: resolved})
		require.NoError(t, err)
		assert.NotContains(t, string(out), raw)
	})
}

// TestCheck_HiddenBodyVersion pins that the version of a row whose body the
// reviewer cannot read stays the same when the stored body changes.
func TestCheck_HiddenBodyVersion(t *testing.T) {
	assert.Equal(t, acl.ContentField, canonical.BodyField)
	eachBackend(t, func(t *testing.T, f *applyFixture) {
		t.Helper()
		ops := f.propose(t, patchOp("T-1", set("title", "b")))
		f.fields.hidden = map[string]bool{acl.ContentField: true}
		before := f.check(t, ops)[0].Rows[0].Version
		f.livePatch(t, nil, new("another body\n"))
		assert.Equal(t, before, f.check(t, ops)[0].Rows[0].Version)
		f.fields.hidden = nil
		assert.NotEqual(t, before, f.check(t, ops)[0].Rows[0].Version)
	})
}

func TestCheckResolution(t *testing.T) {
	setup := func(t *testing.T) (*applyFixture, string) {
		t.Helper()
		f := newApplyFixture(t, concBackends[0].open(t))
		ops := f.propose(t, patchOp("T-1", set("title", "b")))
		return f, f.check(t, ops)[0].Rows[0].Version
	}
	t.Run("a changed row", func(t *testing.T) {
		f, version := setup(t)
		f.livePatch(t, set("lane", "slow"), nil)
		_, err := f.cs.CheckResolution(f.ctx, row("T-1"), "title", version)
		resolution, ok := errors.AsType[*entitymanager.ResolutionError](err)
		require.True(t, ok, "got %v", err)
		assert.True(t, resolution.Stale)
		assert.ErrorIs(t, err, store.ErrConflict)
	})
	t.Run("an unreadable property", func(t *testing.T) {
		f, version := setup(t)
		f.fields.hidden = map[string]bool{"title": true}
		_, err := f.cs.CheckResolution(f.ctx, row("T-1"), "title", version)
		_, ok := errors.AsType[*entitymanager.ResolutionError](err)
		assert.True(t, ok, "got %v", err)
	})
	t.Run("a reader without update rights", func(t *testing.T) {
		f, version := setup(t)
		f.as(t, "bob", writemode.Live)
		_, err := f.cs.CheckResolution(f.ctx, row("T-1"), "title", version)
		requireForbidden(t, err)
	})
	t.Run("a hidden row equals a missing one", func(t *testing.T) {
		f, _ := setup(t)
		_, hidden := f.cs.CheckResolution(f.ctx, row("V-1"), "title", "x")
		_, missing := f.cs.CheckResolution(f.ctx, row("V-9"), "title", "x")
		require.ErrorIs(t, hidden, entitymanager.ErrEntityNotFound)
		assert.Equal(t, redactID(hidden.Error()), redactID(missing.Error()))
	})
}

// resolve resolves property of the op at i for the row as it is now, by
// reviewer by.
func (f *applyFixture) resolve(
	t *testing.T, ops []entitymanager.ApplyOp, i int, property string, hunk int,
	choice entitymanager.ResolveChoice, by string,
) {
	t.Helper()
	version := f.check(t, ops)[i].Rows[0].Version
	raw, err := f.cs.CheckResolution(f.ctx, ops[i].Ref, property, version)
	require.NoError(t, err)
	ops[i].Resolved = append(ops[i].Resolved, entitymanager.Resolution{
		Conflict: entitymanager.Conflict{Property: property, Hunk: hunk},
		Choice:   choice, Version: raw, By: by,
	})
}

func TestApply_Resolutions(t *testing.T) {
	t.Run("take proposed, applied by a second reviewer", func(t *testing.T) {
		eachBackend(t, func(t *testing.T, f *applyFixture) {
			t.Helper()
			ops := f.propose(t, patchOp("T-1", set("title", "b")))
			f.livePatch(t, set("title", "z"), nil)
			f.resolve(t, ops, 0, "title", 0, entitymanager.TakeProposed, "carol")
			assert.Equal(t, []string{"1:applies", "1.title:applies"}, states(f.check(t, ops)))
			assert.Equal(t, []string{"applied"}, f.mustApply(t, ops))
			assert.Equal(t, "b", f.get(t, row("T-1")).Properties["title"])
			updates := f.auditOps(audit.OpUpdateEntity)
			require.NotEmpty(t, updates)
			assert.Equal(t, "carol", updates[len(updates)-1].ProposedBy.ResolvedBy)
		})
	})
	t.Run("keep live leaves the property out", func(t *testing.T) {
		eachBackend(t, func(t *testing.T, f *applyFixture) {
			t.Helper()
			ops := f.propose(t, patchOp("T-1", set("title", "b", "lane", "fast")))
			f.livePatch(t, set("title", "z"), nil)
			f.resolve(t, ops, 0, "title", 0, entitymanager.KeepLive, "alice")
			assert.Equal(t, []string{"1:applies", "1.lane:applies", "1.title:already"}, states(f.check(t, ops)))
			assert.Equal(t, []string{"applied"}, f.mustApply(t, ops))
			got := f.get(t, row("T-1"))
			assert.Equal(t, "z", got.Properties["title"])
			assert.Equal(t, "fast", got.Properties["lane"])
		})
	})
	t.Run("an op with nothing left is already", func(t *testing.T) {
		eachBackend(t, func(t *testing.T, f *applyFixture) {
			t.Helper()
			ops := f.propose(t, patchOp("T-1", set("title", "b")))
			f.livePatch(t, set("title", "z"), nil)
			f.resolve(t, ops, 0, "title", 0, entitymanager.KeepLive, "alice")
			assert.Equal(t, []string{"already"}, f.mustApply(t, ops))
		})
	})
	t.Run("a row a resolution left unwritten is compared in the transaction", func(t *testing.T) {
		eachBackend(t, func(t *testing.T, f *applyFixture) {
			t.Helper()
			ops := f.propose(t, patchOp("T-1", set("title", "b")), patchOp("T-2", set("title", "x")))
			f.livePatch(t, set("title", "z"), nil)
			f.resolve(t, ops, 0, "title", 0, entitymanager.KeepLive, "alice")
			f.hooks.onCall = func() {
				f.hooks.onCall = nil
				_, err := f.mgr.PatchEntity(f.ctx, "T-1", entity.Patch{Properties: set("lane", "slow")})
				assert.NoError(t, err)
			}
			_, err := f.apply(ops)
			assert.Equal(t, []int{1}, refusedOps(t, err))
			requireConflict(t, err, "title")
		})
	})
	t.Run("keep live on the first op of a chain refuses the later ones", func(t *testing.T) {
		eachBackend(t, func(t *testing.T, f *applyFixture) {
			t.Helper()
			ops := f.propose(t, patchOp("T-1", set("title", "b")), patchOp("T-1", set("title", "c")))
			f.livePatch(t, set("title", "z"), nil)
			f.resolve(t, ops, 0, "title", 0, entitymanager.KeepLive, "alice")
			_, err := f.apply(ops)
			assert.Equal(t, []int{2}, refusedOps(t, err))
		})
	})
	t.Run("a resolution of a later op of a chain does not count", func(t *testing.T) {
		eachBackend(t, func(t *testing.T, f *applyFixture) {
			t.Helper()
			ops := f.propose(t, patchOp("T-1", set("title", "b")), patchOp("T-1", set("title", "c")))
			f.livePatch(t, set("title", "z"), nil)
			f.resolve(t, ops, 1, "title", 0, entitymanager.TakeProposed, "alice")
			_, err := f.apply(ops)
			requireConflict(t, err, "title")
		})
	})
	t.Run("a readable change after the resolution is a conflict again", func(t *testing.T) {
		eachBackend(t, func(t *testing.T, f *applyFixture) {
			t.Helper()
			ops := f.propose(t, patchOp("T-1", set("title", "b")))
			f.livePatch(t, set("title", "z"), nil)
			f.resolve(t, ops, 0, "title", 0, entitymanager.TakeProposed, "alice")
			f.livePatch(t, set("lane", "slow"), nil)
			assert.Equal(t, []string{"1:conflict", "1.title:conflict"}, states(f.check(t, ops)))
			_, err := f.apply(ops)
			requireConflict(t, err, "title")
			assert.Equal(t, "z", f.get(t, row("T-1")).Properties["title"])
		})
	})
	t.Run("a hidden change after the resolution is a conflict again", func(t *testing.T) {
		eachBackend(t, func(t *testing.T, f *applyFixture) {
			t.Helper()
			f.fields.hidden = map[string]bool{"hidden": true}
			ops := f.propose(t, patchOp("T-1", set("title", "b")))
			f.livePatch(t, set("title", "z"), nil)
			f.resolve(t, ops, 0, "title", 0, entitymanager.TakeProposed, "alice")
			f.livePatch(t, set("hidden", "moved"), nil)
			_, err := f.apply(ops)
			requireConflict(t, err, "title")
		})
	})
	t.Run("keep live on a hunk", func(t *testing.T) {
		eachBackend(t, func(t *testing.T, f *applyFixture) {
			t.Helper()
			f.livePatch(t, nil, new("- one\n- two\n- three\n- four\n- five"))
			ops := f.propose(t, withText(patchOp("T-1", nil), "- ONE\n- two\n- three\n- four\n- Five"))
			f.livePatch(t, nil, new("- one\n- two\n- three\n- four\n- FIVE"))
			f.resolve(t, ops, 0, "", 2, entitymanager.KeepLive, "alice")
			assert.Equal(t, []string{"1:applies", "1.body:applies applies already"}, states(f.check(t, ops)))
			assert.Equal(t, []string{"applied"}, f.mustApply(t, ops))
			assert.Equal(t, "- ONE\n- two\n- three\n- four\n- FIVE", f.get(t, row("T-1")).Content)
		})
	})
	t.Run("take proposed on the whole body", func(t *testing.T) {
		eachBackend(t, func(t *testing.T, f *applyFixture) {
			t.Helper()
			ops := f.propose(t, withText(patchOp("T-1", nil), "mine"))
			f.livePatch(t, nil, new("theirs"))
			f.resolve(t, ops, 0, "", 0, entitymanager.TakeProposed, "alice")
			assert.Equal(t, []string{"applied"}, f.mustApply(t, ops))
			assert.Equal(t, "mine", f.get(t, row("T-1")).Content)
		})
	})
	t.Run("a resolution of a hidden property does not count", func(t *testing.T) {
		eachBackend(t, func(t *testing.T, f *applyFixture) {
			t.Helper()
			ops := f.propose(t, patchOp("T-1", set("hidden", "b")))
			f.livePatch(t, set("hidden", "z"), nil)
			f.resolve(t, ops, 0, "hidden", 0, entitymanager.TakeProposed, "carol")
			f.fields.hidden = map[string]bool{"hidden": true}
			_, err := f.apply(ops)
			requireConflict(t, err, "hidden")
		})
	})
}

func TestCheck_ResolvedByStaysOffOtherWrites(t *testing.T) {
	eachBackend(t, func(t *testing.T, f *applyFixture) {
		t.Helper()
		ops := f.propose(t, patchOp("T-1", set("title", "b")))
		f.mustApply(t, ops)
		updates := f.auditOps(audit.OpUpdateEntity)
		require.NotEmpty(t, updates)
		assert.Empty(t, updates[len(updates)-1].ProposedBy.ResolvedBy)
	})
}

// TestCheck_SharedDiffBudget pins that the body diffs of one Check share
// [entitymanager.MaxBodyEdits]: past it, a body is judged as one unit.
func TestCheck_SharedDiffBudget(t *testing.T) {
	f := newApplyFixture(t, concBackends[0].open(t))
	f.as(t, "alice", writemode.Live)
	var inserted strings.Builder
	for i := range entitymanager.MaxBodyEdits / 8 {
		fmt.Fprintf(&inserted, "- new %d\n", i)
	}
	base := "- one\n- two\n"
	proposed, live := "- one\n"+inserted.String()+"- two\n", base+"- live"
	var changes []entitymanager.ChangeOp
	for range 10 {
		e, err := f.mgr.CreateEntity(f.ctx, &entity.Entity{Type: "ticket", Content: base,
			Properties: map[string]any{"title": "t"}}, entity.CreateOptions{})
		require.NoError(t, err)
		changes = append(changes, withText(patchOp(e.Entity.ID, nil), proposed))
	}
	ops := f.propose(t, changes...)
	for _, op := range ops {
		_, err := f.mgr.PatchEntity(f.ctx, op.Ref.ID, entity.Patch{Content: &live})
		require.NoError(t, err)
	}
	var whole, split int
	for _, c := range f.check(t, ops) {
		if len(c.Rows[0].Body.Hunks) == 0 {
			whole++
		} else {
			split++
		}
	}
	assert.Equal(t, 8, split, "the bodies within the budget are split")
	assert.Equal(t, 2, whole, "the bodies past the budget are one unit")
}
