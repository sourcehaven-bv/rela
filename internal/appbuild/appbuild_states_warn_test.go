//go:build !memorybackend

// The memorybackend build gives every build a new empty store, so the rows
// a first build seeds are gone when the second one starts.

package appbuild_test

import (
	"context"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/Sourcehaven-BV/rela/internal/appbuild/backendtest"
	"github.com/Sourcehaven-BV/rela/internal/entity"
)

// seedTickets writes TKT-001 and closes the store before the startup check.
// Sorting puts the implicit face first. The filesystem store refuses to
// create it once a named face has claimed the id.
func seedTickets(t *testing.T, dsn, root string, rows map[entity.Face]string) {
	t.Helper()
	svc, err := newOnDisk(t, dsn, root)
	if err != nil {
		t.Fatalf("appbuild.New: %v", err)
	}
	for _, face := range slices.Sorted(maps.Keys(rows)) {
		e := entity.New("TKT-001", "ticket")
		e.Face = face
		e.Properties["title"] = rows[face]
		if err := svc.Store().CreateEntity(context.Background(), e); err != nil {
			t.Fatalf("seed TKT-001@%s: %v", face, err)
		}
	}
	if err := svc.Close(); err != nil {
		t.Fatal(err)
	}
}

// TKT-DOFYR1: a project whose store already holds content-state rows boots
// with
// a warning (never a refusal — a schema edit must not brick the
// project), pointing the operator at `rela analyze states`.
//
// Reuses the warn-capture helper from the membership-warning tests —
// same no-t.Parallel() constraint (global slog).
func TestBuild_StateRows_WarnAtStartup(t *testing.T) {
	root := t.TempDir()
	writeMetamodel(t, root)
	dsn := backendtest.DSN(t)
	seedTickets(t, dsn, root, map[entity.Face]string{"": "default", "draft": "draft"})

	logs := captureWarnings(t)

	svc, err := newOnDisk(t, dsn, root)
	if err != nil {
		t.Fatalf("appbuild.New: %v", err)
	}
	defer svc.Close()

	got := logs()
	for _, want := range []string{"content-state rows", "analyze states"} {
		if !strings.Contains(got, want) {
			t.Errorf("startup warning missing %q; logs:\n%s", want, got)
		}
	}
}

// A faceless project must stay silent — the warning must not become
// boot noise.
func TestBuild_NoStateRows_NoWarning(t *testing.T) {
	root := t.TempDir()
	writeMetamodel(t, root)
	dsn := backendtest.DSN(t)
	seedTickets(t, dsn, root, map[entity.Face]string{"": "plain"})

	logs := captureWarnings(t)

	svc, err := newOnDisk(t, dsn, root)
	if err != nil {
		t.Fatalf("appbuild.New: %v", err)
	}
	defer svc.Close()

	if got := logs(); strings.Contains(got, "content-state rows") {
		t.Errorf("expected no state warning, got logs:\n%s", got)
	}
}
