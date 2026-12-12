package httpapi

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Sourcehaven-BV/rela/internal/acl"
	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/metamodel"
	"github.com/Sourcehaven-BV/rela/internal/project"
)

// newReadPathsExportApp registers a transform that copies a project file
// listed in sandbox.read to its output, in an app whose project directory is a
// temporary one. The export handler reads that root through its production
// wiring.
func newReadPathsExportApp(t *testing.T) (*App, string, *acl.Declarative) {
	t.Helper()
	requireCp(t)
	root := t.TempDir()
	app := newExportApp(t)
	s := app.State()
	meta := *s.Meta
	meta.Transforms = map[string]metamodel.TransformDef{
		"header": {
			From:     "markdown",
			Command:  []string{"cp", "{project}/templates/pdf/header.txt", "{out}"},
			Produces: "text/plain",
			Sandbox:  metamodel.TransformSandbox{Read: []string{"templates/pdf"}},
		},
	}
	app.schema.Publish(&Schema{Cfg: s.Cfg, Meta: &meta, StyleMap: s.StyleMap,
		StyledTypes: s.StyledTypes, OpenAPIGen: s.OpenAPIGen})
	app.paths = &project.Context{Root: root, CacheDir: filepath.Join(root, ".rela")}

	seedEntity(app, &entity.Entity{ID: "TKT-001", Type: "ticket",
		Properties: map[string]any{"title": "Do the thing"}})
	d := mustNewACL(t, &acl.Policy{
		Roles:       map[string]acl.RoleDef{"admin": {Read: []string{"ticket", "feature"}}},
		Assignments: map[string]string{"alice": "admin"},
	}, app.store)
	setTestACL(t, app, d)
	return app, root, d
}

func TestExport_Entity_ReadsListedProjectFile(t *testing.T) {
	app, root, d := newReadPathsExportApp(t)
	dir := filepath.Join(root, "templates", "pdf")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "header.txt"), []byte("project header\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	ctx := gateCtxFor(aliceCtx(), t, d)

	rec := exportEntity(ctx, app, "ticket", "TKT-001", "header")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body=%s", rec.Code, rec.Body)
	}
	if got := rec.Body.String(); got != "project header\n" {
		t.Fatalf("body = %q, want the listed project file", got)
	}
}

func TestExport_Entity_MissingReadPathFailsWithoutDetail(t *testing.T) {
	app, root, d := newReadPathsExportApp(t)
	ctx := gateCtxFor(aliceCtx(), t, d)

	rec := exportEntity(ctx, app, "ticket", "TKT-001", "header")
	if rec.Code != http.StatusInternalServerError || !strings.Contains(rec.Body.String(), "export_failed") {
		t.Fatalf("status = %d, want 500 export_failed; body=%s", rec.Code, rec.Body)
	}
	resolved, err := filepath.EvalSymlinks(root)
	if err != nil {
		t.Fatal(err)
	}
	for _, leak := range []string{root, resolved, "templates/pdf", "sandbox.read"} {
		if strings.Contains(rec.Body.String(), leak) {
			t.Errorf("error body names %q: %s", leak, rec.Body)
		}
	}
}
