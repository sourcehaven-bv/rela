package entitymanager_test

import (
	"context"
	"testing"

	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/entitymanager"
	"github.com/Sourcehaven-BV/rela/internal/principal"
	"github.com/Sourcehaven-BV/rela/internal/store"
	"github.com/Sourcehaven-BV/rela/internal/store/memstore"
)

// TestPatchEntity_ContentGate pins the body check (TKT-263EZCV): a field-gated
// handle and a grant's write ask the gate when a patch changes the body, and
// only then; an ungated handle without a grant does not ask.
func TestPatchEntity_ContentGate(t *testing.T) {
	t.Parallel()
	body := func(s string) *string { return &s }

	tests := []struct {
		name    string
		gated   bool
		grant   bool
		content *string
		props   map[string]any
		asked   int
		refused bool
	}{
		{name: "gated handle, body changed", gated: true, content: body("new"), asked: 1, refused: true},
		{name: "gated handle, body resent unchanged", gated: true, content: body("old"),
			props: map[string]any{"title": "T2"}},
		{name: "gated handle, no body", gated: true, props: map[string]any{"title": "T2"}},
		{name: "grant write, body changed", grant: true, content: body("new"), asked: 1, refused: true},
		{name: "grant write, body unchanged", grant: true, content: body("old")},
		{name: "ungated handle", content: body("new")},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			gate := &recordingGate{contentDenied: true}
			st := memstore.New()
			mgr := newUngatedPatchManager(t, gate, st)
			if tc.gated {
				mgr = entitymanager.FieldGated(mgr)
			}
			seedTask(t, st, "TASK-1", map[string]any{"title": "T"}, "old")
			row := mustGet(t, st, "TASK-1")
			patch := entity.Patch{Properties: tc.props, Content: tc.content}
			ctx := principal.With(context.Background(), principal.Principal{User: "alice", Tool: principal.ToolDataEntry})

			var err error
			if tc.grant {
				grant, gerr := mgr.AuthorizeUpdate(ctx, row)
				if gerr != nil {
					t.Fatalf("AuthorizeUpdate: %v", gerr)
				}
				_, err = grant.PatchEntity(ctx, "TASK-1", patch)
			} else {
				_, err = mgr.PatchEntity(ctx, "TASK-1", patch)
			}
			if (err != nil) != tc.refused {
				t.Fatalf("PatchEntity err = %v, want refused %v", err, tc.refused)
			}
			if gate.contentCalls != tc.asked {
				t.Errorf("content gate asked %d times, want %d", gate.contentCalls, tc.asked)
			}
			if tc.refused {
				assertBody(t, st, "old")
			}
		})
	}
}

// assertBody fails t unless TASK-1's stored body is want.
func assertBody(t *testing.T, st store.Store, want string) {
	t.Helper()
	if got := mustGet(t, st, "TASK-1").Content; got != want {
		t.Errorf("body = %q, want %q", got, want)
	}
}
