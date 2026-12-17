package proposer_test

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Sourcehaven-BV/rela/internal/acl"
	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/entitymanager"
	"github.com/Sourcehaven-BV/rela/internal/flowcfg/transitions"
	"github.com/Sourcehaven-BV/rela/internal/proposer"
	"github.com/Sourcehaven-BV/rela/internal/store"
	"github.com/Sourcehaven-BV/rela/internal/testutil/logtest"
)

// TestWriter_RecordsOnlyRefusals: an error of the planner is recorded as a
// denied write when it is a known refusal. Any other goes to the log. It is not
// parallel, because it replaces the default logger.
func TestWriter_RecordsOnlyRefusals(t *testing.T) {
	denied := &acl.ForbiddenError{Decision: acl.Decision{RuleKind: "policy", RuleID: "ticket"}}
	for name, tc := range map[string]struct {
		err  error
		want string
	}{
		"forbidden":     {denied, "rule_kind=policy rule_id=ticket)"},
		"validation":    {&entitymanager.ValidationError{}, "rule_id=invalid)"},
		"computed":      {&entitymanager.ComputedWriteError{}, "rule_id=invalid)"},
		"file":          {&entitymanager.FileWriteError{}, "rule_id=invalid)"},
		"earlier":       {&entitymanager.PlanRefusedError{}, "rule_id=earlier-change)"},
		"missing":       {fmt.Errorf("%w: T-1", entitymanager.ErrEntityNotFound), "rule_id=not-found)"},
		"missing edge":  {fmt.Errorf("delete relation: %w", store.ErrNotFound), "rule_id=not-found)"},
		"exists":        {fmt.Errorf("%w: T-1", entitymanager.ErrEntityAlreadyExists), "rule_id=exists)"},
		"has relations": {entity.ErrHasRelations, "rule_id=has-relations)"},
		"face":          {entitymanager.ErrFaceRequired, "rule_id=invalid)"},
		"transition":    {fmt.Errorf("%w: status", transitions.ErrIllegalTransition), "rule_id=transition)"},

		"database":      {errors.New("connection reset"), ""},
		"lookup":        {fmt.Errorf("highest existing ID: %w", errors.New("too many clients")), ""},
		"time is up":    {fmt.Errorf("query: %w", context.DeadlineExceeded), ""},
		"row timed out": {fmt.Errorf("%w: %w", entitymanager.ErrEntityNotFound, context.DeadlineExceeded), ""},
		"no identity":   {acl.ErrNoIdentity, ""},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t)
			logged := logtest.Capture(t, slog.LevelWarn)
			f.deps.Planner = refusingPlanner{err: tc.err}
			w, err := proposer.New(f.deps)
			require.NoError(t, err)
			ctx, _, _ := f.open(t)
			_, err = w.PatchEntity(ctx, "T-1", setTitle("x"))
			require.ErrorIs(t, err, tc.err)
			if tc.want == "" {
				assert.Empty(t, f.denied())
				assert.Contains(t, logged(), "could not be checked")
				return
			}
			require.Len(t, f.denied(), 1)
			assert.Contains(t, f.denied()[0].Summary, tc.want)
			assert.Empty(t, logged())
		})
	}
}

// TestWriter_RealRefusals: what the real planner refuses is recorded with the
// class of the refusal.
func TestWriter_RealRefusals(t *testing.T) {
	t.Parallel()
	patch := func(id string, p entity.Patch) func(ctx context.Context, w *proposer.Writer) error {
		return func(ctx context.Context, w *proposer.Writer) error {
			_, err := w.PatchEntity(ctx, id, p)
			return err
		}
	}
	relate := func(key entity.RelationKey) func(ctx context.Context, w *proposer.Writer) error {
		return func(ctx context.Context, w *proposer.Writer) error {
			_, err := w.CreateRelation(ctx, key, entity.RelationOptions{})
			return err
		}
	}
	create := func(e *entity.Entity, opts entity.CreateOptions) func(ctx context.Context, w *proposer.Writer) error {
		return func(ctx context.Context, w *proposer.Writer) error {
			_, err := w.CreateEntity(ctx, e, opts)
			return err
		}
	}
	page := &entity.Entity{Type: "page", Properties: map[string]any{"title": "x"}}
	edge := entity.RelationKey{From: "T-1", Type: "depends-on", To: "T-2"}
	for name, tc := range map[string]struct {
		do   func(ctx context.Context, w *proposer.Writer) error
		want string
	}{
		"missing row":    {patch("T-99", setTitle("x")), "not-found"},
		"hidden row":     {patch("V-1", setTitle("x")), "not-found"},
		"row operation":  {patch("T-1", entity.Patch{Rows: map[string][]entity.RowOp{"title": {{}}}}), "invalid"},
		"missing end":    {relate(entity.RelationKey{From: "T-1", Type: "depends-on", To: "T-99"}), "not-found"},
		"wrong end":      {relate(entity.RelationKey{From: "T-1", Type: "depends-on", To: "P-1"}), "invalid"},
		"relation":       {relate(edge), "exists"},
		"custom id":      {create(ticket("x"), entity.CreateOptions{ID: "T-50"}), "invalid"},
		"no face":        {create(page, entity.CreateOptions{ID: "P-7"}), "invalid"},
		"unknown face":   {create(page, entity.CreateOptions{ID: "P-7", Face: "other"}), "invalid"},
		"existing row":   {create(page, entity.CreateOptions{ID: "P-1", Face: "draft"}), "exists"},
		"delete nothing": {func(ctx context.Context, w *proposer.Writer) error { return del(ctx, w, "T-99") }, "not-found"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newFixture(t)
			ctx, _, _ := f.open(t)
			require.Error(t, tc.do(ctx, f.w))
			require.Len(t, f.denied(), 1)
			assert.Contains(t, f.denied()[0].Summary, "rule_id="+tc.want+")")
		})
	}
}

func del(ctx context.Context, w *proposer.Writer, id string) error {
	_, err := w.DeleteEntity(ctx, id, false)
	return err
}
