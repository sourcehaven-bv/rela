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
	storage "github.com/Sourcehaven-BV/rela/internal/storage/raw"
)

const typedTriggerMeta = `
entities:
  meter:
    label: Meter
    id_prefix: M
    properties:
      reading: { type: integer }
      prices: { type: decimal, list: true }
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
  prices-changed:
    on:
      entity: meter
      property: prices
    outputs:
      - set:
          properties:
            note: "prices"
`

// typedTriggerPatch returns a function that stores M-1 with the properties
// in before, sends body to the PATCH handler, and returns the note that a
// trigger set.
func typedTriggerPatch(t *testing.T) func(t *testing.T, before map[string]any, body string) any {
	t.Helper()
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
	if err := st.CreateEntity(ctx, &entity.Entity{ID: "M-1", Type: "meter"}); err != nil {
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

	return func(t *testing.T, before map[string]any, body string) any {
		t.Helper()
		if err := st.UpdateEntity(ctx, &entity.Entity{ID: "M-1", Type: "meter", Properties: before}); err != nil {
			t.Fatal(err)
		}
		rec := patchEntityAs(alice, t, app, d, "meter", "meters", "M-1", body, nil)
		if rec.Code != http.StatusOK {
			t.Fatalf("PATCH = %d %s", rec.Code, rec.Body)
		}
		e, err := st.GetEntity(ctx, entity.Ref{ID: "M-1"})
		if err != nil {
			t.Fatal(err)
		}
		return e.Properties["note"]
	}
}

// TestPatch_IntegerPropertyFiresTrigger: a PATCH that sends a JSON number
// fires an `on.property` trigger on an integer property, and one that
// writes the same number back fires nothing.
func TestPatch_IntegerPropertyFiresTrigger(t *testing.T) {
	patch := typedTriggerPatch(t)
	if got := patch(t, map[string]any{"reading": 1}, `{"properties":{"reading":5}}`); got != "five" {
		t.Errorf("note = %v, want the trigger to set it to five", got)
	}
	if got := patch(t, map[string]any{"reading": int64(5)}, `{"properties":{"reading":5.0}}`); got != nil {
		t.Errorf("note = %v, want no firing for an unchanged number", got)
	}
}

// TestPatch_DecimalListTrigger: a PATCH that writes a decimal list back
// with the same numbers in another form fires no `on.property` trigger,
// and one that changes a number does.
func TestPatch_DecimalListTrigger(t *testing.T) {
	patch := typedTriggerPatch(t)
	before := func() map[string]any { return map[string]any{"prices": []any{"12.50", "3"}} }
	if got := patch(t, before(), `{"properties":{"prices":["12.5","3.0"]}}`); got != nil {
		t.Errorf("note = %v, want no firing for unchanged numbers", got)
	}
	if got := patch(t, before(), `{"properties":{"prices":["12.5","4"]}}`); got != "prices" {
		t.Errorf("note = %v, want the trigger to set it to prices", got)
	}
}
