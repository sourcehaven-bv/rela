package httpapi

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Sourcehaven-BV/rela/internal/acl"
	"github.com/Sourcehaven-BV/rela/internal/affordances"
	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/metamodel"
	"github.com/Sourcehaven-BV/rela/internal/store"
)

// incomingSourceMeta declares a faced `policy` and an unfaced `feature`, with
// an edge of each shape into `feature`: from an unfaced source (`links`), from
// a faced source scoped to the identity (`implements`), and from a faced
// source scoped to the content (`cites`).
func incomingSourceMeta(t *testing.T) *metamodel.Metamodel {
	t.Helper()
	m, err := metamodel.Parse([]byte(`
entities:
  policy:
    label: Policy
    id_prefix: POL
    faces:
      draft: {}
      published: { label: Published }
    properties:
      title: { type: string }
  feature:
    label: Feature
    id_prefix: FEAT
    properties:
      title: { type: string }
relations:
  links:
    from: [feature]
    to: [feature]
    properties: { reason: { type: string }, secret: { type: string } }
  implements:
    from: [policy]
    to: [feature]
    properties: { reason: { type: string }, secret: { type: string } }
  cites:
    from: [policy]
    to: [feature]
    scope: content
    properties: { reason: { type: string }, secret: { type: string } }
`))
	if err != nil {
		t.Fatalf("parse metamodel: %v", err)
	}
	return m
}

// incomingSourceApp wires the compiled policy behind the field resolver. alice
// may write both types and sees only the `reason` meta key of every edge, so
// `secret` is hidden on the source of each.
func incomingSourceApp(t *testing.T) (*App, *acl.Declarative) {
	t.Helper()
	yes := true
	grant := func(relType string) acl.RelationGrant {
		return acl.RelationGrant{Relation: relType, Create: &yes, Remove: &yes,
			Visible: []acl.FieldGrant{{Field: "reason"}}}
	}
	app, d := facedAppWith(t, incomingSourceMeta(t), policyPublishedScope(), func(st store.Store) *acl.Declarative {
		return mustNewACL(t, &acl.Policy{
			Roles: map[string]acl.RoleDef{"editor": {
				Read:   []string{"policy@draft", "policy@published", "feature"},
				Create: []string{"policy@draft", "policy@published", "feature"},
				Update: []string{"policy@draft", "policy@published", "feature"},
				Delete: []string{"policy@draft", "policy@published", "feature"},
				Relations: map[string][]acl.RelationGrant{
					"policy":  {grant("implements"), grant("cites")},
					"feature": {grant("links")},
				},
			}},
			Assignments: map[string]string{"alice": "editor"},
		}, st)
	})
	feat2 := &entity.Entity{ID: "FEAT-2", Type: "feature", Properties: map[string]any{"title": "g"}}
	if err := app.store.CreateEntity(t.Context(), feat2); err != nil {
		t.Fatalf("seed FEAT-2: %v", err)
	}
	resolver, err := affordances.New(app.State().Meta, storeRelationLookup{st: app.store}, d)
	if err != nil {
		t.Fatalf("affordances.New: %v", err)
	}
	setTestResolver(t, app, &policyResolver{inner: resolver})
	return app, d
}

// TestV1IncomingRelationWrite_JudgesMetaOnSource pins that an incoming
// relation write judges meta and If-Match on the edge's source row, picked as
// a GET of the edge from its source picks it (BUG-0AT37VX). The ETag of that
// GET is the one the incoming create serves, and the one an incoming PATCH or
// DELETE accepts.
func TestV1IncomingRelationWrite_JudgesMetaOnSource(t *testing.T) {
	tests := []struct {
		name       string
		relType    string
		sourceType string
		plural     string
		source     string
	}{
		{"unfaced source", "links", "feature", "features", "FEAT-2"},
		{"faced source, identity-scoped edge", "implements", "policy", "policys", "POL-1"},
		{"faced source, content-scoped edge", "cites", "policy", "policys", "POL-1@published"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			app, d := incomingSourceApp(t)
			do := func(
				method, path, body, ifMatch string, h func(*httptest.ResponseRecorder, *http.Request),
			) *httptest.ResponseRecorder {
				t.Helper()
				req := asAlice(t, d, httptest.NewRequest(method, path, strings.NewReader(body)))
				req.Header.Set("Content-Type", "application/json")
				if ifMatch != "" {
					req.Header.Set("If-Match", ifMatch)
				}
				rec := httptest.NewRecorder()
				h(rec, req)
				return rec
			}
			targetPath := "/api/v1/features/FEAT-1/relations/" + tc.relType
			incomingPath := targetPath + "/" + tc.source + "?direction=incoming"
			onTarget := func(rec *httptest.ResponseRecorder, req *http.Request) {
				app.entities.handleV1RelationTarget(rec, req, "feature", "FEAT-1", tc.relType, tc.source)
			}
			getFromSource := func() string {
				t.Helper()
				rec := do(http.MethodGet, "/api/v1/"+tc.plural+"/"+tc.source+"/relations/"+tc.relType+"/FEAT-1",
					"", "", func(rec *httptest.ResponseRecorder, req *http.Request) {
						app.entities.handleV1RelationTarget(rec, req, tc.sourceType, tc.source, tc.relType, "FEAT-1")
					})
				if rec.Code != http.StatusOK || rec.Header().Get("ETag") == "" {
					t.Fatalf("GET from the source = %d %s, want 200 with an ETag", rec.Code, rec.Body)
				}
				if strings.Contains(rec.Body.String(), "s3cr3t") {
					t.Fatalf("GET served meta hidden on the source: %s", rec.Body)
				}
				return rec.Header().Get("ETag")
			}

			created := do(http.MethodPost, targetPath,
				`{"id":"`+tc.source+`","direction":"incoming","meta":{"reason":"r","secret":"s3cr3t"}}`, "",
				createOnFeature(app, tc.relType))
			if got := decodeRelationCreated(t, created); got.Meta["reason"] != "r" || got.Meta["secret"] != nil {
				t.Errorf("create served meta %v, want reason only", got.Meta)
			}
			if got, want := created.Header().Get("ETag"), getFromSource(); got != want {
				t.Errorf("create ETag %q, want GET's %q", got, want)
			}

			if rec := do(http.MethodPatch, incomingPath, `{"direction":"incoming","meta":{"reason":"r2"}}`,
				`"wrong"`, onTarget); rec.Code != http.StatusPreconditionFailed {
				t.Errorf("PATCH with a wrong If-Match = %d %s, want 412", rec.Code, rec.Body)
			}

			patched := do(http.MethodPatch, incomingPath, `{"direction":"incoming","meta":{"reason":"r2"}}`,
				getFromSource(), onTarget)
			if patched.Code != http.StatusOK {
				t.Fatalf("PATCH with GET's ETag = %d %s, want 200", patched.Code, patched.Body)
			}
			if strings.Contains(patched.Body.String(), "s3cr3t") || !strings.Contains(patched.Body.String(), "r2") {
				t.Errorf("PATCH served %s, want reason r2 and no secret", patched.Body)
			}
			if got, want := patched.Header().Get("ETag"), getFromSource(); got != want {
				t.Errorf("PATCH ETag %q, want GET's %q", got, want)
			}
			if !strings.Contains(storedMeta(t, app, tc.relType), "s3cr3t") {
				t.Fatal("the PATCH dropped the hidden key, so the check above proves nothing")
			}

			wrong := do(http.MethodDelete, incomingPath, "", `"wrong"`, onTarget)
			if wrong.Code != http.StatusPreconditionFailed {
				t.Errorf("DELETE with a wrong If-Match = %d %s, want 412", wrong.Code, wrong.Body)
			}
			deleted := do(http.MethodDelete, incomingPath, "", getFromSource(), onTarget)
			if deleted.Code != http.StatusNoContent {
				t.Fatalf("DELETE with GET's ETag = %d %s, want 204", deleted.Code, deleted.Body)
			}
			if storedMeta(t, app, tc.relType) != "" {
				t.Error("DELETE left the edge in place")
			}
		})
	}
}

// storedMeta returns the raw meta of the one stored relType edge into
// FEAT-1, formatted, or "" when there is none.
func storedMeta(t *testing.T, app *App, relType string) string {
	t.Helper()
	for rel, err := range app.store.ListRelations(t.Context(), store.RelationQuery{Type: relType, To: "FEAT-1"}) {
		if err != nil {
			t.Fatalf("ListRelations: %v", err)
		}
		return fmt.Sprint(rel.Properties)
	}
	return ""
}

// createOnFeature returns a handler that creates a relType edge on FEAT-1.
func createOnFeature(app *App, relType string) func(*httptest.ResponseRecorder, *http.Request) {
	return func(rec *httptest.ResponseRecorder, req *http.Request) {
		app.write.handleV1CreateRelation(rec, req, "feature", "FEAT-1", relType) //nolint:contextcheck // ctx rides on req
	}
}
