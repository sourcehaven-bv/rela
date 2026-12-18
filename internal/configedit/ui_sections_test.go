package configedit

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/Sourcehaven-BV/rela/internal/configtree"
	"github.com/Sourcehaven-BV/rela/internal/migration"
)

const oldLayoutDataEntry = `app:
  name: Tasks
  about:
    version: v1
# quick entry
quick_entry:
  form: f
`

func migrateDataEntry(b []byte) (migrated []byte, applied []string, err error) {
	m, err := migration.MigrateBytes("app.yaml", b, migration.FileTypeDataEntry, nil)
	for _, d := range m.Applied {
		applied = append(applied, d.Migration.Name())
	}
	return m.Data, applied, err
}

func newOldLayoutHarness(t *testing.T) *harness {
	t.Helper()
	h := newHarness(t, counts{}, nil)
	h.files["app.yaml"] = []byte(oldLayoutDataEntry)
	h.svc.deps.MigrateDataEntry = migrateDataEntry
	return h
}

// TestSave_OldUILayoutWritesUIDeck pins design decision 1 of PLAN-8M09Z02:
// the Configure space reads app.yaml through the migrations, so an
// edit of the old layout is judged on ui.deck and the save writes ui.deck.
func TestSave_OldUILayoutWritesUIDeck(t *testing.T) {
	h := newOldLayoutHarness(t)
	snap, err := h.svc.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	de := snap.DataEntry.(*configtree.Map)
	if _, ok := de.Get("quick_entry"); ok {
		t.Fatal("the snapshot shows the old layout")
	}
	ui, _ := de.Get("ui")
	deck, _ := ui.(*configtree.Map).Get("deck")
	qe, _ := deck.(*configtree.Map).Get("quick_entry")
	qe.(*configtree.Map).Set("form", "g")
	raw, err := json.Marshal(de)
	if err != nil {
		t.Fatal(err)
	}
	res, err := h.svc.Save(context.Background(), &Draft{BaseVersion: snap.Version, DataEntry: raw})
	if err != nil {
		t.Fatal(err)
	}
	if !res.Saved || len(res.Problems) > 0 {
		t.Fatalf("result = %+v", res)
	}
	got := string(h.files["app.yaml"])
	for _, want := range []string{"ui:\n", "  deck:\n", "form: g", "    about:\n      version: v1", "# quick entry"} {
		if !strings.Contains(got, want) {
			t.Errorf("written file lacks %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "\nquick_entry:") {
		t.Errorf("the old layout was written back:\n%s", got)
	}
	if after, err := h.svc.Snapshot(); err != nil || after.Version != res.Version {
		t.Errorf("version after save = %v, %v; want %s", after, err, res.Version)
	}
	recs := h.audit.Records()
	if len(recs) != 1 || !strings.Contains(recs[0].Summary, "; app.yaml migrated: ui-sections-to-ui-deck") {
		t.Errorf("audit = %+v, want the migration named", recs)
	}
}

// TestSave_UnmigratedAuditHasNoMigrationNote pins that a save of a file
// already in the current layout names no app.yaml migration.
func TestSave_UnmigratedAuditHasNoMigrationNote(t *testing.T) {
	h := newHarness(t, counts{}, nil)
	h.svc.deps.MigrateDataEntry = migrateDataEntry
	res, err := h.svc.Save(context.Background(), h.draft(t, func(s *configtree.Map) { s.Set("description", "x") }))
	if err != nil || !res.Saved {
		t.Fatalf("save = %+v, %v", res, err)
	}
	if recs := h.audit.Records(); len(recs) != 1 || strings.Contains(recs[0].Summary, "migrated") {
		t.Errorf("audit = %+v", recs)
	}
}

// TestSave_OldUILayoutChangedOnDiskConflicts pins that the version of an
// old-layout file is that of the bytes on disk: any change to them after
// the snapshot, even to exactly the migrated form, is a conflict.
func TestSave_OldUILayoutChangedOnDiskConflicts(t *testing.T) {
	migrated, _, err := migrateDataEntry([]byte(oldLayoutDataEntry))
	if err != nil {
		t.Fatal(err)
	}
	for name, onDisk := range map[string][]byte{
		"other content": []byte("app:\n  name: Other\n"),
		"migrated form": migrated,
	} {
		t.Run(name, func(t *testing.T) {
			h := newOldLayoutHarness(t)
			snap, err := h.svc.Snapshot()
			if err != nil {
				t.Fatal(err)
			}
			h.files["app.yaml"] = onDisk
			_, err = h.svc.Save(context.Background(), &Draft{BaseVersion: snap.Version})
			if !errors.Is(err, ErrConflict) {
				t.Fatalf("err = %v, want ErrConflict", err)
			}
			if !bytes.Equal(h.files["app.yaml"], onDisk) {
				t.Errorf("the file was overwritten:\n%s", h.files["app.yaml"])
			}
		})
	}
}

// TestSave_OldUILayoutWrittenByAnySave pins that a save which changes
// nothing still writes the migrated app.yaml.
func TestSave_OldUILayoutWrittenByAnySave(t *testing.T) {
	h := newOldLayoutHarness(t)
	snap, err := h.svc.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	res, err := h.svc.Save(context.Background(), &Draft{BaseVersion: snap.Version})
	if err != nil || !res.Saved {
		t.Fatalf("save = %+v, %v", res, err)
	}
	if got := string(h.files["app.yaml"]); !strings.Contains(got, "deck:") {
		t.Errorf("app.yaml not migrated:\n%s", got)
	}
}

func TestRead_MigrationErrorIsUnsupported(t *testing.T) {
	h := newHarness(t, counts{}, nil)
	h.svc.deps.MigrateDataEntry = func([]byte) ([]byte, []string, error) { return nil, nil, context.Canceled }
	if _, err := h.svc.Snapshot(); err == nil || !strings.Contains(err.Error(), "cannot be edited") {
		t.Fatalf("err = %v", err)
	}
}
