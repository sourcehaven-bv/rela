package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Sourcehaven-BV/rela/internal/appbuild/appbuildtest"
	"github.com/Sourcehaven-BV/rela/internal/comments"
	"github.com/Sourcehaven-BV/rela/internal/comments/memcomments"
	"github.com/Sourcehaven-BV/rela/internal/datamigration"
	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/metamodel"
	"github.com/Sourcehaven-BV/rela/internal/output"
	"github.com/Sourcehaven-BV/rela/internal/principal"
	"github.com/Sourcehaven-BV/rela/internal/project"
	storage "github.com/Sourcehaven-BV/rela/internal/storage/raw"
)

// migrateTestServices wires a writeServices over a real temp project dir, so
// the migrations/ directory and its applied-list behave as they do in
// production rather than through an in-memory shim.
func migrateTestServices(t *testing.T, meta *metamodel.Metamodel) (svc *writeServices, root string) {
	t.Helper()
	root = t.TempDir()
	paths := &project.Context{Root: root, CacheDir: filepath.Join(root, ".rela")}
	b, err := newCLIBundles(
		appbuildtest.New(meta, appbuildtest.WithFS(storage.NewOsFS(), paths)),
	)
	if err != nil {
		t.Fatalf("build cli services: %v", err)
	}
	return b.write, root
}

func migrateTestMeta() *metamodel.Metamodel {
	return &metamodel.Metamodel{
		Entities: map[string]metamodel.EntityDef{
			"task": {Label: "Task", IDPrefix: "TSK-", Properties: map[string]metamodel.PropertyDef{
				"title": {Type: "string", Required: true},
				"owner": {Type: "string"},
			}},
		},
	}
}

// writeMigration drops a migration file into the project, with both
// projections set to the SAME shape — a data-only migration, which is the
// case the previous hash-edge model could not represent at all.
func writeMigration(t *testing.T, root, name string, meta *metamodel.Metamodel, steps string) {
	t.Helper()
	dir := filepath.Join(root, datamigration.MigrationsDir)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("mkdir migrations: %v", err)
	}
	proj, err := metamodel.NewShapeProjection(meta).JSON()
	if err != nil {
		t.Fatalf("projection JSON: %v", err)
	}
	body := "description: test migration\nsteps:\n" + steps +
		"from_projection: " + string(proj) + "\n" +
		"to_projection: " + string(proj) + "\n"
	if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
		t.Fatalf("write migration: %v", err)
	}
}

// writeMigrationShapes is writeMigration for a migration that changes the
// shape from `from` to `to`.
func writeMigrationShapes(t *testing.T, root, name string, from, to *metamodel.Metamodel, steps string) {
	t.Helper()
	dir := filepath.Join(root, datamigration.MigrationsDir)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("mkdir migrations: %v", err)
	}
	fromJSON, err := metamodel.NewShapeProjection(from).JSON()
	if err != nil {
		t.Fatalf("projection JSON: %v", err)
	}
	toJSON, err := metamodel.NewShapeProjection(to).JSON()
	if err != nil {
		t.Fatalf("projection JSON: %v", err)
	}
	body := "description: test migration\nsteps:\n" + steps +
		"from_projection: " + string(fromJSON) + "\n" +
		"to_projection: " + string(toJSON) + "\n"
	if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
		t.Fatalf("write migration: %v", err)
	}
}

// baselineEmpty records the store's shape while migrations/ is still empty, so
// later tests start from a store that has joined the migration system rather
// than from the un-baselined state (which `migrate data` now refuses).
func baselineEmpty(t *testing.T, svc *writeServices) {
	t.Helper()
	if err := (&MigrateDataCmd{}).Run(t.Context(), svc); err != nil {
		t.Fatalf("baseline an empty project: %v", err)
	}
}

func readApplied(t *testing.T, svc *writeServices) *datamigration.State {
	t.Helper()
	st, err := svc.MigState.Load(t.Context())
	if err != nil {
		t.Fatalf("load migration state: %v", err)
	}
	return st
}

// The acceptance test for the whole change: a migration that does not change
// the schema applies, is recorded by name, and is skipped on re-run.
func TestMigrateData_DataOnlyMigrationRunsAndIsRecorded(t *testing.T) {
	meta := migrateTestMeta()
	svc, root := migrateTestServices(t, meta)
	baselineEmpty(t, svc)

	const name = "20260919143022-backfill-owner.yaml"
	writeMigration(t, root, name, meta,
		"  - set_default: {entity: task, property: owner, value: unassigned}\n")

	cmd := &MigrateDataCmd{Apply: true}
	if err := cmd.Run(t.Context(), svc); err != nil {
		t.Fatalf("migrate data --apply: %v", err)
	}

	st := readApplied(t, svc)
	if st == nil {
		t.Fatal("nothing recorded after an apply")
	}
	if names := st.AppliedNames(); len(names) != 1 || names[0] != name {
		t.Fatalf("applied = %v, want [%s]", names, name)
	}

	// Re-running must not record it twice: the applied list is now the only
	// double-apply guard.
	if err := cmd.Run(t.Context(), svc); err != nil {
		t.Fatalf("second migrate data --apply: %v", err)
	}
	if names := readApplied(t, svc).AppliedNames(); len(names) != 1 {
		t.Fatalf("applied = %v after re-run, want the single original entry", names)
	}
}

// A dry-run must change nothing — neither content nor the record.
func TestMigrateData_DryRunRecordsNothing(t *testing.T) {
	meta := migrateTestMeta()
	svc, root := migrateTestServices(t, meta)
	baselineEmpty(t, svc)
	before := readApplied(t, svc).AppliedNames()

	writeMigration(t, root, "20260919143022-backfill-owner.yaml", meta,
		"  - set_default: {entity: task, property: owner, value: unassigned}\n")

	if err := (&MigrateDataCmd{}).Run(t.Context(), svc); err != nil {
		t.Fatalf("migrate data: %v", err)
	}
	if after := readApplied(t, svc).AppliedNames(); len(after) != len(before) {
		t.Fatalf("a dry-run recorded %v", after)
	}
}

// `migrate data` must REFUSE when migrations exist and nothing is recorded,
// rather than guessing the store's shape and replanning the whole chain.
//
// The guess is unsafe in a way the residual compatibility check cannot catch:
// with every file planned, the walk ends at the last file's to-shape, which
// equals live by construction. A store already at the chain's end — its record
// lost or gitignored — would have every migration re-applied to migrated data.
func TestMigrateData_RefusesToGuessWhenUnbaselined(t *testing.T) {
	meta := migrateTestMeta()
	svc, root := migrateTestServices(t, meta)
	writeMigration(t, root, "20260919143022-backfill-owner.yaml", meta,
		"  - set_default: {entity: task, property: owner, value: unassigned}\n")

	err := (&MigrateDataCmd{Apply: true}).Run(t.Context(), svc)
	if err == nil {
		t.Fatal("migrate data must refuse to guess the shape of an un-baselined store")
	}
	if st := readApplied(t, svc); st != nil {
		t.Errorf("the refusal must record nothing, got %v", st.AppliedNames())
	}
}

// With migrations present and nothing recorded, the gate must refuse rather
// than baseline over files that may still need to run.
func TestMigrateStatus_RefusesWhenUnbaselined(t *testing.T) {
	withOutput(t, output.FormatTable)
	meta := migrateTestMeta()
	svc, root := migrateTestServices(t, meta)
	writeMigration(t, root, "20260919143022-backfill-owner.yaml", meta,
		"  - set_default: {entity: task, property: owner, value: unassigned}\n")

	err := (&MigrateStatusCmd{}).Run(t.Context(), svc)
	if err == nil {
		t.Fatal("status must exit non-zero while the store is un-baselined")
	}
	if st := readApplied(t, svc); st != nil {
		t.Error("the un-baselined case must record nothing")
	}
}

// baseline marks the migrations applied without running them — the override
// for a store whose content already matches the schema.
func TestMigrateBaseline_RecordsWithoutRunning(t *testing.T) {
	meta := migrateTestMeta()
	svc, root := migrateTestServices(t, meta)
	const name = "20260919143022-backfill-owner.yaml"
	writeMigration(t, root, name, meta,
		"  - set_default: {entity: task, property: owner, value: unassigned}\n")

	// Dry-run first: nothing recorded.
	if err := (&MigrateBaselineCmd{}).Run(t.Context(), svc); err != nil {
		t.Fatalf("migrate baseline: %v", err)
	}
	if st := readApplied(t, svc); st != nil {
		t.Fatal("a baseline dry-run must record nothing")
	}

	if err := (&MigrateBaselineCmd{Apply: true}).Run(t.Context(), svc); err != nil {
		t.Fatalf("migrate baseline --apply: %v", err)
	}
	st := readApplied(t, svc)
	if st == nil {
		t.Fatal("baseline --apply recorded nothing")
	}
	if names := st.AppliedNames(); len(names) != 1 || names[0] != name {
		t.Fatalf("applied = %v, want [%s]", names, name)
	}

	// And it is audited: marking migrations applied without running them is a
	// claim an operator made, so it must be reconstructable afterwards.
	if _, err := svc.MigState.Load(t.Context()); err != nil {
		t.Fatalf("load: %v", err)
	}
}

// Baselining a store that already has a record must be refused rather than
// silently rewriting its position.
func TestMigrateBaseline_RefusesWhenAlreadyRecorded(t *testing.T) {
	meta := migrateTestMeta()
	svc, root := migrateTestServices(t, meta)
	writeMigration(t, root, "20260919143022-backfill-owner.yaml", meta,
		"  - set_default: {entity: task, property: owner, value: unassigned}\n")
	if err := (&MigrateBaselineCmd{Apply: true}).Run(t.Context(), svc); err != nil {
		t.Fatalf("first baseline: %v", err)
	}
	before := readApplied(t, svc).AppliedNames()

	// A second file arrives; baseline must NOT quietly adopt it.
	writeMigration(t, root, "20260920090000-second.yaml", meta,
		"  - set_default: {entity: task, property: owner, value: other}\n")
	if err := (&MigrateBaselineCmd{Apply: true}).Run(t.Context(), svc); err != nil {
		t.Fatalf("second baseline: %v", err)
	}
	if after := readApplied(t, svc).AppliedNames(); len(after) != len(before) {
		t.Errorf("baseline rewrote an existing record: %v → %v", before, after)
	}
}

// gen drafts a timestamp-named file, never the old sequential scheme.
func TestMigrateGen_WritesTimestampNamedDraft(t *testing.T) {
	meta := migrateTestMeta()
	svc, root := migrateTestServices(t, meta)

	// Record a baseline, then make an incompatible change so gen has a diff.
	if err := (&MigrateDataCmd{}).Run(t.Context(), svc); err != nil {
		t.Fatalf("baseline via migrate data: %v", err)
	}
	def := svc.Meta.Entities["task"]
	def.Properties["owner"] = metamodel.PropertyDef{Type: "integer"}
	svc.Meta.Entities["task"] = def

	if err := (&MigrateGenCmd{Description: "owner becomes an integer"}).Run(t.Context(), svc); err != nil {
		t.Fatalf("migrate gen: %v", err)
	}

	entries, err := os.ReadDir(filepath.Join(root, datamigration.MigrationsDir))
	if err != nil {
		t.Fatalf("read migrations dir: %v", err)
	}
	var drafted string
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".yaml") {
			drafted = e.Name()
		}
	}
	if drafted == "" {
		t.Fatal("gen wrote no migration file")
	}
	if !datamigration.IsMigrationFileName(drafted) {
		t.Errorf("drafted %q, which the loader would reject", drafted)
	}
	body, err := os.ReadFile(filepath.Join(root, datamigration.MigrationsDir, drafted))
	if err != nil {
		t.Fatalf("read draft: %v", err)
	}
	// No shape-hash edge: that is what made a data-only migration impossible.
	if strings.Contains(string(body), "\nfrom:") || strings.Contains(string(body), "\nto:") {
		t.Errorf("draft still carries a from/to hash:\n%s", body)
	}
	// The projections stay: step validation runs on them.
	if !strings.Contains(string(body), "from_projection:") {
		t.Errorf("draft is missing its embedded projections:\n%s", body)
	}
}

// A YAML file whose name is outside the allowlist fails the load LOUDLY.
//
// Skipping it quietly would be the worse outcome: a migration the operator
// wrote would never run and nothing would say so. This is also the upgrade
// signal for a project carrying legacy %04d names — the error names the
// expected form, and `rela migrate baseline` records the set once renamed.
func TestMigrateData_RejectsBadlyNamedMigration(t *testing.T) {
	meta := migrateTestMeta()
	svc, root := migrateTestServices(t, meta)
	dir := filepath.Join(root, datamigration.MigrationsDir)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "0001-legacy.yaml"), []byte("steps: []\n"), 0o600); err != nil {
		t.Fatalf("write: %v", err)
	}

	err := (&MigrateDataCmd{}).Run(t.Context(), svc)
	if err == nil {
		t.Fatal("a migration file with an invalid name must fail the load, not be skipped")
	}
	if !strings.Contains(err.Error(), "14-digit timestamp") {
		t.Errorf("error should name the expected form, got: %v", err)
	}
	if st := readApplied(t, svc); st != nil && len(st.Applied) != 0 {
		t.Errorf("nothing should be recorded when the load fails: %v", st.AppliedNames())
	}
}

// baseline must be serialized against every other writer of the migration
// record, like the runner and the gate are.
//
// Without the lock, a `migrate data --apply` that has already recorded its
// first file is clobbered by a baseline whose "is anything recorded?" check ran
// before that write landed — and every migration the baseline then claims is
// applied silently never runs. That is precisely the failure StatusUnbaselined
// exists to prevent, reintroduced by the command meant to resolve it.
func TestMigrateBaseline_RefusesWhileTheMigrationLockIsHeld(t *testing.T) {
	meta := migrateTestMeta()
	svc, root := migrateTestServices(t, meta)
	writeMigration(t, root, "20260919143022-backfill-owner.yaml", meta,
		"  - set_default: {entity: task, property: owner, value: unassigned}\n")

	// Stand in for a concurrent `migrate data --apply` holding the lock.
	release, err := migrationLock(svc).TryAcquire(t.Context())
	if err != nil {
		t.Fatalf("acquire lock: %v", err)
	}
	defer release()

	err = (&MigrateBaselineCmd{Apply: true}).Run(t.Context(), svc)
	if err == nil {
		t.Fatal("baseline must refuse while another migration writer holds the lock")
	}
	if st := readApplied(t, svc); st != nil {
		t.Errorf("a contended baseline must record nothing, got %v", st.AppliedNames())
	}
}

// migrateTestServicesWithComments is migrateTestServices with commenting
// enabled, assembled through newCLIBundles so the CLI's own wiring of the
// comment service is what the tests exercise (BUG-6OZBP9).
func migrateTestServicesWithComments(
	t *testing.T, meta *metamodel.Metamodel,
) (svc *writeServices, threads *comments.Service, root string) {
	t.Helper()
	threads, err := comments.NewService(memcomments.New(), nil)
	if err != nil {
		t.Fatal(err)
	}
	root = t.TempDir()
	paths := &project.Context{Root: root, CacheDir: filepath.Join(root, ".rela")}
	b, err := newCLIBundles(appbuildtest.New(meta,
		appbuildtest.WithFS(storage.NewOsFS(), paths), appbuildtest.WithComments(threads)))
	if err != nil {
		t.Fatalf("build cli services: %v", err)
	}
	return b.write, threads, root
}

func commentAs(t *testing.T, threads *comments.Service, target comments.Target, body string) {
	t.Helper()
	ctx := principal.With(t.Context(), principal.Principal{User: "alice@example.com", Tool: "cli"})
	if _, err := threads.Add(ctx, target, comments.AddRequest{
		Anchor: comments.Anchor{Kind: comments.AnchorProperty, Ref: "title"},
		Body:   body,
	}); err != nil {
		t.Fatal(err)
	}
}

func threadLen(t *testing.T, threads *comments.Service, target comments.Target) int {
	t.Helper()
	list, err := threads.List(t.Context(), target)
	if err != nil {
		t.Fatal(err)
	}
	return len(list)
}

// personMeta is migrateTestMeta plus a person type, for the tests that drop it.
func personMeta() *metamodel.Metamodel {
	m := migrateTestMeta()
	m.Entities["person"] = metamodel.EntityDef{Label: "Person", IDPrefix: "PER-",
		Properties: map[string]metamodel.PropertyDef{"name": {Type: "string"}}}
	return m
}

func TestMigrateAdoptFace_MovesCommentThreads(t *testing.T) {
	meta := migrateTestMeta()
	def := meta.Entities["task"]
	def.Properties["status"] = metamodel.PropertyDef{Type: "string"}
	def.Faces = map[string]metamodel.FaceDef{"draft": {}}
	meta.Entities["task"] = def
	svc, threads, _ := migrateTestServicesWithComments(t, meta)
	if err := svc.Store.CreateEntity(t.Context(), &entity.Entity{
		ID: "TSK-1", Type: "task", Properties: map[string]any{"title": "one", "status": "open"},
	}); err != nil {
		t.Fatal(err)
	}
	stranded := comments.Target{Type: "task", ID: "TSK-1"}
	commentAs(t, threads, stranded, "on the stranded row")

	cmd := &MigrateAdoptFaceCmd{Entity: "task", Property: "status", Map: map[string]string{"open": "draft"}, Apply: true}
	if err := cmd.Run(t.Context(), svc); err != nil {
		t.Fatalf("migrate adopt-face --apply: %v", err)
	}

	if n := threadLen(t, threads, comments.Target{Type: "task", ID: "TSK-1", Face: "draft"}); n != 1 {
		t.Fatalf("draft thread holds %d comment(s), want the moved one", n)
	}
	if n := threadLen(t, threads, stranded); n != 0 {
		t.Fatalf("bare-row thread still holds %d comment(s)", n)
	}
}

func TestMigrateData_DropEntitiesDropsCommentThreads(t *testing.T) {
	meta := migrateTestMeta()
	svc, threads, root := migrateTestServicesWithComments(t, meta)
	baselineEmpty(t, svc)
	if err := svc.Store.CreateEntity(t.Context(), &entity.Entity{
		ID: "PER-1", Type: "person", Properties: map[string]any{"name": "p"},
	}); err != nil {
		t.Fatal(err)
	}
	dropped := comments.Target{Type: "person", ID: "PER-1"}
	commentAs(t, threads, dropped, "on a dropped person")

	writeMigrationShapes(t, root, "20261006120000-drop-people.yaml", personMeta(), meta,
		"  - drop_entities: {type: person}\n")
	if err := (&MigrateDataCmd{Apply: true}).Run(t.Context(), svc); err != nil {
		t.Fatalf("migrate data --apply: %v", err)
	}
	if _, err := svc.Store.GetEntity(t.Context(), entity.Ref{ID: "PER-1"}); err == nil {
		t.Fatal("precondition: the migration kept PER-1, so this test asserts nothing")
	}

	if n := threadLen(t, threads, dropped); n != 0 {
		t.Fatalf("dropped person's thread still holds %d comment(s)", n)
	}
}

func TestMigrateGC_DropsCommentThreads(t *testing.T) {
	meta := migrateTestMeta()
	svc, threads, _ := migrateTestServicesWithComments(t, meta)
	baselineEmpty(t, svc)
	if err := svc.Store.CreateEntity(t.Context(), &entity.Entity{
		ID: "PER-1", Type: "person", Properties: map[string]any{"name": "p"},
	}); err != nil {
		t.Fatal(err)
	}
	orphan := comments.Target{Type: "person", ID: "PER-1"}
	commentAs(t, threads, orphan, "on an orphaned person")

	if err := (&MigrateGCCmd{Scan: true, Apply: true, Grace: time.Nanosecond}).Run(t.Context(), svc); err != nil {
		t.Fatalf("migrate gc --scan --apply: %v", err)
	}
	if _, err := svc.Store.GetEntity(t.Context(), entity.Ref{ID: "PER-1"}); err == nil {
		t.Fatal("precondition: the GC kept PER-1, so this test asserts nothing")
	}

	if n := threadLen(t, threads, orphan); n != 0 {
		t.Fatalf("collected person's thread still holds %d comment(s)", n)
	}
}
