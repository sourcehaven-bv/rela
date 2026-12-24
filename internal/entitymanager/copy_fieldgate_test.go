package entitymanager_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/Sourcehaven-BV/rela/internal/acl"
	"github.com/Sourcehaven-BV/rela/internal/affordances"
	"github.com/Sourcehaven-BV/rela/internal/audit"
	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/entitymanager"
	"github.com/Sourcehaven-BV/rela/internal/flowcfg/transitions"
	"github.com/Sourcehaven-BV/rela/internal/metamodel"
	"github.com/Sourcehaven-BV/rela/internal/store"
	"github.com/Sourcehaven-BV/rela/internal/store/memstore"
)

func newCopyFieldGateManager(t *testing.T, gate entitymanager.FieldWriteGate) (*entitymanager.Manager, store.Store) {
	t.Helper()
	st := memstore.New()
	meta, err := metamodel.Parse([]byte(copyAuthzMeta))
	if err != nil {
		t.Fatalf("metamodel.Parse: %v", err)
	}
	mgr, err := entitymanager.New(entitymanager.Deps{
		Store: st, Meta: meta, Templater: nopTemplater{}, Audit: audit.Nop{}, ACL: acl.NopACL{},
		Transitions: transitions.NoTransitions(), FieldGate: gate,
		Copies:      entitymanager.CopyDeps{Guard: allowGuard{allow: true}, ReadGate: entitymanager.AllowAllCopyReadGate{}},
		AnchorGuard: entitymanager.NopAnchorGuard{},
	})
	if err != nil {
		t.Fatalf("entitymanager.New: %v", err)
	}
	return entitymanager.FieldGated(mgr), st
}

// TestCopy_UnguardedCopyPassesTheFieldGate: an unguarded copy writes its
// mapped fields only where the caller may write them, as a create or a
// patch would (BUG-KABQT1).
func TestCopy_UnguardedCopyPassesTheFieldGate(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	src := &entity.Entity{ID: "TKT-1", Type: "ticket", Properties: map[string]any{"title": "T", "points": 3}}

	t.Run("a denied mapped field refuses the create", func(t *testing.T) {
		t.Parallel()
		mgr, st := newCopyFieldGateManager(t, &recordingGate{denied: map[string]bool{"points": true}})
		seedRaw(ctx, t, st, src.Clone())
		if _, err := mgr.CopyState(ctx, entitymanager.CopyRequest{Definition: "spawn", SourceID: "TKT-1", TargetID: "TKT-9"}); !isFieldWriteError(err) {
			t.Fatalf("expected the field gate to refuse the copy, got %v", err)
		}
		if _, err := st.GetEntity(ctx, entity.Ref{ID: "TKT-9"}); err == nil {
			t.Error("the refused copy created TKT-9")
		}
	})

	t.Run("the gate judges the mapped fields as a create", func(t *testing.T) {
		t.Parallel()
		gate := &recordingGate{}
		mgr, st := newCopyFieldGateManager(t, gate)
		seedRaw(ctx, t, st, src.Clone())
		if _, err := mgr.CopyState(ctx, entitymanager.CopyRequest{Definition: "spawn", SourceID: "TKT-1", TargetID: "TKT-9"}); err != nil {
			t.Fatalf("CopyState: %v", err)
		}
		if gate.createCalls != 1 || gate.lastSet["points"] != 3 || gate.lastSet["title"] != "T" {
			t.Errorf("createCalls=%d set=%v, want one create check with title and points", gate.createCalls, gate.lastSet)
		}
	})

	t.Run("an update is judged on the changed fields", func(t *testing.T) {
		t.Parallel()
		gate := &recordingGate{denied: map[string]bool{"tags": true}}
		mgr, st := newCopyFieldGateManager(t, gate)
		seedRaw(ctx, t, st, src.Clone())
		seedRaw(ctx, t, st, &entity.Entity{ID: "TKT-2", Type: "ticket",
			Properties: map[string]any{"title": "old", "points": 3}})
		if _, err := mgr.CopyState(ctx, entitymanager.CopyRequest{
			Definition: "spawn", SourceID: "TKT-1", TargetID: "TKT-2",
		}); err != nil {
			t.Fatalf("CopyState: %v", err)
		}
		if gate.calls != 1 || len(gate.lastSet) != 1 || gate.lastSet["title"] != "T" {
			t.Errorf("calls=%d set=%v, want one update check with only the changed title", gate.calls, gate.lastSet)
		}
	})

	t.Run("a denied changed field refuses the update", func(t *testing.T) {
		t.Parallel()
		mgr, st := newCopyFieldGateManager(t, &recordingGate{denied: map[string]bool{"title": true}})
		seedRaw(ctx, t, st, src.Clone())
		seedRaw(ctx, t, st, &entity.Entity{ID: "TKT-2", Type: "ticket", Properties: map[string]any{"title": "old"}})
		if _, err := mgr.CopyState(ctx, entitymanager.CopyRequest{
			Definition: "spawn", SourceID: "TKT-1", TargetID: "TKT-2",
		}); !isFieldWriteError(err) {
			t.Fatalf("expected the field gate to refuse the copy, got %v", err)
		}
		if v, _ := st.GetEntity(ctx, entity.Ref{ID: "TKT-2"}); v.Properties["title"] != "old" {
			t.Errorf("TKT-2 must be untouched; got %v", v.Properties)
		}
	})

	t.Run("a guarded copy is authorized by its guard", func(t *testing.T) {
		t.Parallel()
		gate := &recordingGate{denied: map[string]bool{"title": true}}
		mgr, st := newCopyFieldGateManager(t, gate)
		seedRaw(ctx, t, st, &entity.Entity{ID: "PAGE-1", Type: "page", Face: "published",
			Properties: map[string]any{"title": "PUBLISHED"}})
		if _, err := mgr.CopyState(ctx, entitymanager.CopyRequest{Definition: "revert-draft", SourceID: "PAGE-1"}); err != nil {
			t.Fatalf("guarded copy: %v", err)
		}
		if gate.calls+gate.createCalls != 0 {
			t.Errorf("gate asked %d times for a guarded copy, want 0", gate.calls+gate.createCalls)
		}
	})
}

// TestCopy_GuardedCrossEntityCopyPassesTheFieldGate: a guard stands in for
// the field check only where it stands in for the write check, so a guarded
// cross-entity copy is judged like an unguarded one.
func TestCopy_GuardedCrossEntityCopyPassesTheFieldGate(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	mgr, st := newCopyFieldGateManager(t, &recordingGate{denied: map[string]bool{"title": true}})
	seedRaw(ctx, t, st, &entity.Entity{ID: "TKT-1", Type: "ticket", Properties: map[string]any{"title": "T"}})
	if _, err := mgr.CopyState(ctx, entitymanager.CopyRequest{
		Definition: "guarded-spawn", SourceID: "TKT-1", TargetID: "PAGE-9",
	}); !isFieldWriteError(err) {
		t.Fatalf("expected the field gate to refuse the guarded cross-entity copy, got %v", err)
	}
}

// isFieldWriteError reports a refusal by the field gate: the recordingGate's
// own error, or the affordance gate's typed one.
func isFieldWriteError(err error) bool {
	var fe *affordances.FieldWriteError
	return errors.As(err, &fe) || (err != nil && strings.HasPrefix(err.Error(), "field write denied: "))
}

// TestCopy_FieldVerdictIsAskedAgainInTheTransaction: an update copy asks the
// gate's recheck inside its write, like a PATCH (TKT-XI7IDBS), so a refusal
// that starts after the first check still stops the write.
func TestCopy_FieldVerdictIsAskedAgainInTheTransaction(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	gate := &recordingGate{recheck: true, denied: map[string]bool{}}
	gate.onCheck = func(context.Context) {
		gate.denied["title"] = true
	}
	mgr, st := newCopyFieldGateManager(t, gate)
	seedRaw(ctx, t, st, &entity.Entity{ID: "TKT-1", Type: "ticket", Properties: map[string]any{"title": "T"}})
	seedRaw(ctx, t, st, &entity.Entity{ID: "TKT-2", Type: "ticket", Properties: map[string]any{"title": "old"}})
	if _, err := mgr.CopyState(ctx, entitymanager.CopyRequest{
		Definition: "spawn", SourceID: "TKT-1", TargetID: "TKT-2",
	}); !isFieldWriteError(err) {
		t.Fatalf("expected the recheck to refuse the copy, got %v", err)
	}
	if v, _ := st.GetEntity(ctx, entity.Ref{ID: "TKT-2"}); v.Properties["title"] != "old" {
		t.Errorf("TKT-2 must be untouched; got %v", v.Properties)
	}
}
