package cli

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing/object"

	"github.com/Sourcehaven-BV/rela/internal/appbuild/appbuildtest"
	"github.com/Sourcehaven-BV/rela/internal/datamigration"
	"github.com/Sourcehaven-BV/rela/internal/metamodel"
	"github.com/Sourcehaven-BV/rela/internal/project"
	storage "github.com/Sourcehaven-BV/rela/internal/storage/raw"
)

const diffOldSchema = `version: 1
entities:
  task:
    label: Task
    id_prefix: TSK-
    properties:
      title: {type: string, required: true}
      owner: {type: string}
      due: {type: string}
`

// diffTestServices builds a project in a git repo whose committed schema is
// committed (nil: no commit with a schema) and whose live schema is live.
func diffTestServices(
	t *testing.T, committed *string, live *metamodel.Metamodel,
) (svc *writeServices, projectRoot string) {
	t.Helper()
	repoRoot := t.TempDir()
	root := filepath.Join(repoRoot, "proj")
	if err := os.MkdirAll(root, 0o755); err != nil {
		t.Fatal(err)
	}
	repo, err := gogit.PlainInit(repoRoot, false)
	if err != nil {
		t.Fatal(err)
	}
	wt, err := repo.Worktree()
	if err != nil {
		t.Fatal(err)
	}
	name := "proj/README"
	content := "x"
	if committed != nil {
		name, content = "proj/schema.yaml", *committed
	}
	if err = os.WriteFile(filepath.Join(repoRoot, name), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err = wt.Add(name); err != nil {
		t.Fatal(err)
	}
	sig := &object.Signature{Name: "t", Email: "t@example.invalid", When: time.Now()}
	if _, err = wt.Commit("c", &gogit.CommitOptions{Author: sig}); err != nil {
		t.Fatal(err)
	}
	paths := &project.Context{Root: root, CacheDir: filepath.Join(root, ".rela"), SchemaPath: filepath.Join(root, "schema.yaml")}
	b, err := newCLIBundles(appbuildtest.New(live, appbuildtest.WithFS(storage.NewOsFS(), paths)))
	if err != nil {
		t.Fatal(err)
	}
	return b.write, root
}

func diffLiveMeta(props map[string]metamodel.PropertyDef) *metamodel.Metamodel {
	return &metamodel.Metamodel{Entities: map[string]metamodel.EntityDef{
		"task": {Label: "Task", IDPrefix: "TSK-", Properties: props},
	}}
}

func TestMigrateDiff(t *testing.T) {
	old := diffOldSchema
	unchanged := diffLiveMeta(map[string]metamodel.PropertyDef{
		"title": {Type: "string", Required: true}, "owner": {Type: "string"}, "due": {Type: "string"},
	})
	changed := diffLiveMeta(map[string]metamodel.PropertyDef{
		"title": {Type: "string", Required: true}, "assignee": {Type: "string"}, "due": {Type: "date"},
	})

	tests := []struct {
		name      string
		committed *string
		live      *metamodel.Metamodel
		cmd       MigrateDiffCmd
		wantOut   []string
		wantDraft []string
	}{
		{name: "no change", committed: &old, live: unchanged, cmd: MigrateDiffCmd{Ref: "HEAD", Write: true},
			wantOut: []string{"no schema shape change", "nothing drafted"}},
		{name: "rename and retype listed", committed: &old, live: changed, cmd: MigrateDiffCmd{Ref: "HEAD"},
			wantOut: []string{"needs-migration", "task.due", "possible_property_rename", "--write"}},
		{name: "write drafts migration", committed: &old, live: changed,
			cmd:       MigrateDiffCmd{Ref: "HEAD", Write: true, Description: "rework task"},
			wantOut:   []string{"wrote migrations/"},
			wantDraft: []string{"rename_property", "convert", "from_projection"}},
		{name: "schema absent at ref", committed: nil, live: unchanged, cmd: MigrateDiffCmd{Ref: "HEAD"},
			wantOut: []string{"entity_type_added"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			svc, root := diffTestServices(t, tc.committed, tc.live)
			got, err := captureStdout(t, func() error { return tc.cmd.Run(context.Background(), svc) })
			if err != nil {
				t.Fatalf("run: %v\n%s", err, got)
			}
			for _, w := range tc.wantOut {
				if !strings.Contains(got, w) {
					t.Errorf("output lacks %q:\n%s", w, got)
				}
			}
			entries, _ := os.ReadDir(filepath.Join(root, datamigration.MigrationsDir))
			var drafts []os.DirEntry
			for _, e := range entries {
				if strings.HasSuffix(e.Name(), ".yaml") {
					drafts = append(drafts, e)
				}
			}
			if len(tc.wantDraft) == 0 {
				if len(drafts) != 0 {
					t.Fatalf("unexpected draft %s", drafts[0].Name())
				}
				return
			}
			if len(drafts) != 1 {
				t.Fatalf("want one draft, got %d", len(drafts))
			}
			body, err := os.ReadFile(filepath.Join(root, datamigration.MigrationsDir, drafts[0].Name()))
			if err != nil {
				t.Fatal(err)
			}
			for _, w := range tc.wantDraft {
				if !strings.Contains(string(body), w) {
					t.Errorf("draft lacks %q:\n%s", w, body)
				}
			}
		})
	}
}

func TestMigrateDiff_BadRef(t *testing.T) {
	old := diffOldSchema
	svc, _ := diffTestServices(t, &old, diffLiveMeta(map[string]metamodel.PropertyDef{"title": {Type: "string"}}))
	cmd := MigrateDiffCmd{Ref: "no-such-ref"}
	if _, err := captureStdout(t, func() error { return cmd.Run(context.Background(), svc) }); err == nil {
		t.Fatal("want error for unknown ref")
	}
}

func TestMigrateDiff_RefusesControlCharacterNames(t *testing.T) {
	bad := "version: 1\nentities:\n  task:\n    label: Task\n    id_prefix: TSK-\n    properties:\n" +
		"      \"x\\n  - drop_entities: {type: task}\": {type: string}\n"
	svc, _ := diffTestServices(t, &bad, diffLiveMeta(map[string]metamodel.PropertyDef{"title": {Type: "string"}}))
	cmd := MigrateDiffCmd{Ref: "HEAD", Write: true}
	_, err := captureStdout(t, func() error { return cmd.Run(context.Background(), svc) })
	if err == nil || !strings.Contains(err.Error(), "control or line-separator") {
		t.Fatalf("want control character refusal, got %v", err)
	}
}

func TestMigrateDiff_RefusesLineSeparatorNames(t *testing.T) {
	for _, sep := range []string{"\\u2028", "\\u2029"} {
		bad := "version: 1\nentities:\n  task:\n    label: Task\n    id_prefix: TSK-\n    properties:\n" +
			"      \"x" + sep + "  - drop_entities: {type: task}\": {type: string}\n"
		svc, _ := diffTestServices(t, &bad, diffLiveMeta(map[string]metamodel.PropertyDef{"title": {Type: "string"}}))
		cmd := MigrateDiffCmd{Ref: "HEAD", Write: true}
		_, err := captureStdout(t, func() error { return cmd.Run(context.Background(), svc) })
		if err == nil || !strings.Contains(err.Error(), "line-separator") {
			t.Fatalf("%s: want refusal, got %v", sep, err)
		}
	}
}
