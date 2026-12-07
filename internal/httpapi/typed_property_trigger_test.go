package httpapi

import (
	"context"
	"net/http"
	"testing"

	"github.com/Sourcehaven-BV/rela/internal/acl"
	"github.com/Sourcehaven-BV/rela/internal/appbuild/appbuildtest"
	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/metamodel"
	"github.com/Sourcehaven-BV/rela/internal/principal"
	"github.com/Sourcehaven-BV/rela/internal/project"
	"github.com/Sourcehaven-BV/rela/internal/storage"
)

const typedTriggerMeta = `
entities:
  meter:
    label: Meter
    id_prefix: M
    properties:
      reading: { type: integer }
      note: { type: string }
`

const typedTriggerFlows = `
triggers:
  reading-changed:
    on:
      entity: meter
      property: reading
      becomes: 5
    outputs:
      - set:
          properties:
            note: "five"
`

// TestPatch_IntegerPropertyFiresTrigger: a PATCH that sends a JSON number
// fires an `on.property` trigger on an integer property, and one that
// writes the same number back fires nothing.
func TestPatch_IntegerPropertyFiresTrigger(t *testing.T) {
	meta, err := metamodel.Parse([]byte(typedTriggerMeta))
	if err != nil {
		t.Fatalf("parse metamodel: %v", err)
	}
	fs := storage.NewMemFS()
	paths := &project.Context{Root: "/project", CacheDir: "/project/.rela"}
	if err := fs.MkdirAll(paths.CacheDir, 0o755); err != nil {
		t.Fatal(err)
	}
	st := appbuildtest.New(meta, appbuildtest.WithFS(fs, paths)).Store()
	ctx := context.Background()
	if err := st.CreateEntity(ctx, &entity.Entity{ID: "M-1", Type: "meter",
		Properties: map[string]any{"reading": 1}}); err != nil {
		t.Fatal(err)
	}
	d := mustNewACL(t, &acl.Policy{
		Roles: map[string]acl.RoleDef{"r": {
			Read: []string{"meter"}, Update: []string{"meter"},
		}},
		Assignments: map[string]string{"alice": "r"},
	}, st)
	svc := appbuildtest.New(meta, appbuildtest.WithFS(fs, paths), appbuildtest.WithStore(st),
		appbuildtest.WithDeclarative(d), appbuildtest.WithTriggers(mustParseTriggers(t, meta, typedTriggerFlows)))
	app := newAppFromParts(&Config{}, nil, newFixture())
	rebindApp(app, fs, paths, svc)
	setTestACL(t, app, d)
	app.schema.Publish(&Schema{Cfg: &Config{}, Meta: meta})
	alice := principal.With(ctx, principal.Principal{User: "alice", Tool: principal.ToolDataEntry})

	note := func() any {
		t.Helper()
		e, err := st.GetEntity(ctx, entity.Ref{ID: "M-1"})
		if err != nil {
			t.Fatal(err)
		}
		return e.Properties["note"]
	}

	rec := patchEntityAs(alice, t, app, d, "meter", "meters", "M-1", `{"properties":{"reading":5}}`, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("PATCH = %d %s", rec.Code, rec.Body)
	}
	if got := note(); got != "five" {
		t.Fatalf("note = %v, want the trigger to set it to five", got)
	}

	if err := st.UpdateEntity(ctx, &entity.Entity{ID: "M-1", Type: "meter",
		Properties: map[string]any{"reading": int64(5)}}); err != nil {
		t.Fatal(err)
	}
	rec = patchEntityAs(alice, t, app, d, "meter", "meters", "M-1", `{"properties":{"reading":5.0}}`, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("PATCH = %d %s", rec.Code, rec.Body)
	}
	if got := note(); got != nil {
		t.Errorf("note = %v, want no firing for an unchanged number", got)
	}
}
