//go:build !memorybackend

// The memorybackend build gives every build a new empty store, so the rows
// a first build seeds are gone when the second one starts.

package appbuild_test

import (
	"context"
	"strings"
	"testing"

	"github.com/Sourcehaven-BV/rela/internal/appbuild/backendtest"
	"github.com/Sourcehaven-BV/rela/internal/entity"
)

// seedTickets stores TKT-001 with the title rows names for each face,
// through a first build over root, and closes that build. The next build
// over the same backend boots over the rows.
func seedTickets(t *testing.T, dsn, root string, rows map[entity.Face]string) {
	t.Helper()
	svc, err := newOnDisk(t, dsn, root)
	if err != nil {
		t.Fatalf("appbuild.New: %v", err)
	}
	for face, title := range rows {
		e := entity.New("TKT-001", "ticket")
		e.Face = face
		e.Properties["title"] = title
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
