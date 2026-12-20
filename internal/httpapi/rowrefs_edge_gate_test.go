package httpapi

import (
	"context"
	"maps"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Sourcehaven-BV/rela/internal/acl"
	"github.com/Sourcehaven-BV/rela/internal/affordances"
	"github.com/Sourcehaven-BV/rela/internal/appbuild/appbuildtest"
	"github.com/Sourcehaven-BV/rela/internal/audit"
	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/metamodel"
	"github.com/Sourcehaven-BV/rela/internal/project"
	storage "github.com/Sourcehaven-BV/rela/internal/storage/raw"
)

const rowRefEdgeMeta = `
entities:
  recipe:
    label: Recipe
    id_prefix: REC
    properties:
      lines:
        type: rows
        rows:
          max: 5
          fields:
            item: {type: string}
          refs:
            item: uses
  ingredient:
    label: Ingredient
    id_prefix: ING
    properties:
      title: {type: string}
relations:
  uses:
    from: [recipe]
    to: [ingredient]
`

// noUsesCreate refuses `uses` creates in the affordance gate only, so the
// ACL probe allows the edge and the transport gate alone refuses it.
type noUsesCreate struct{ *policyResolver }

func (r noUsesCreate) RelationVerdicts(ctx context.Context, e *entity.Entity) RelationVerdicts {
	return denyUses(r.policyResolver.RelationVerdicts(ctx, e))
}

func (r noUsesCreate) UnconditionalRelationVerdicts(ctx context.Context, e *entity.Entity) RelationVerdicts {
	return denyUses(r.policyResolver.UnconditionalRelationVerdicts(ctx, e))
}

func denyUses(v RelationVerdicts) RelationVerdicts {
	out := RelationVerdicts{Types: map[string]RelationVerdict{}}
	maps.Copy(out.Types, v.Types)
	rv := out.Types["uses"]
	rv.Creatable = false
	out.Types["uses"] = rv
	return out
}

// TestRowRefs_RouterAttachesEdgeGate pins that the response gates attach the
// relation affordance gate to a rows write: a cell may not add an edge the
// caller could not add by hand, and the refusal is a denied-write record.
func TestRowRefs_RouterAttachesEdgeGate(t *testing.T) {
	meta, err := metamodel.Parse([]byte(rowRefEdgeMeta))
	if err != nil {
		t.Fatal(err)
	}
	fs := storage.NewMemFS()
	paths := &project.Context{Root: "/project", CacheDir: "/project/.rela"}
	if err = fs.MkdirAll(paths.CacheDir, 0o755); err != nil {
		t.Fatal(err)
	}
	st := appbuildtest.New(meta, appbuildtest.WithFS(fs, paths)).Store()
	ctx := context.Background()
	for _, e := range []*entity.Entity{
		{ID: "REC-1", Type: "recipe", Properties: map[string]any{}},
		{ID: "ING-1", Type: "ingredient", Properties: map[string]any{"title": "i"}},
	} {
		if err = st.CreateEntity(ctx, e); err != nil {
			t.Fatal(err)
		}
	}
	d := mustNewACL(t, &acl.Policy{
		Roles: map[string]acl.RoleDef{"r": {
			Read: []string{"recipe", "ingredient"}, Create: []string{"recipe"}, Update: []string{"recipe"},
		}},
		Assignments: map[string]string{"alice": "r"},
	}, st)
	sink := audit.NewMemory()
	svc := appbuildtest.New(meta, appbuildtest.WithFS(fs, paths), appbuildtest.WithStore(st),
		appbuildtest.WithDeclarative(d), appbuildtest.WithAudit(sink))
	app := newAppFromParts(&Config{}, nil, newFixture())
	rebindApp(app, fs, paths, svc)
	setTestACL(t, app, d)
	app.schema.Publish(&Schema{Cfg: &Config{}, Meta: meta})
	resolver, err := affordances.New(meta, storeRelationLookup{st: st}, d)
	if err != nil {
		t.Fatal(err)
	}
	setTestResolver(t, app, noUsesCreate{&policyResolver{inner: resolver}})

	h := responseGates(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		app.write.handleV1UpdateEntity(w, r, "recipe", "recipes", "REC-1") //nolint:contextcheck // ctx rides on r
	}), app)
	req := httptest.NewRequestWithContext(t.Context(), http.MethodPatch, "/api/v1/recipes/REC-1",
		strings.NewReader(`{"properties":{"lines":[{"item":"ING-1"}]}}`))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, asAlice(t, d, req))
	if rec.Code != http.StatusForbidden {
		t.Fatalf("status = %d %s, want 403", rec.Code, rec.Body.String())
	}
	denied := 0
	for _, r := range sink.Records() {
		if r.Op == audit.OpDeniedWrite {
			denied++
		}
	}
	if denied != 1 {
		t.Fatalf("denied-write records = %d, want 1", denied)
	}
}
