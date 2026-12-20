package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Sourcehaven-BV/rela/internal/entity"
	v1 "github.com/Sourcehaven-BV/rela/pkg/apiwire/v1"
)

// hiddenSecretMetaResolver hides the relation meta key "secret" from reads.
type hiddenSecretMetaResolver struct{ fakeResolver }

func (hiddenSecretMetaResolver) RelationFieldVerdicts(
	context.Context, *entity.Entity, string, []string,
) map[string]bool {
	return map[string]bool{"secret": false}
}

// sourceSecretMetaResolver hides the relation meta key "secret" on edges
// whose source row is hideOn, and shows it on every other row.
type sourceSecretMetaResolver struct {
	fakeResolver
	hideOn string
}

func (r sourceSecretMetaResolver) RelationFieldVerdicts(
	_ context.Context, src *entity.Entity, _ string, _ []string,
) map[string]bool {
	return map[string]bool{"secret": src.ID != r.hideOn}
}

func postRelation(app *App, relType, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, "/api/v1/tickets/TKT-001/relations/"+relType, strings.NewReader(body))
	rec := httptest.NewRecorder()
	app.write.handleV1CreateRelation(rec, req, "ticket", "TKT-001", relType)
	return rec
}

func decodeRelationCreated(t *testing.T, rec *httptest.ResponseRecorder) v1.RelationCreated {
	t.Helper()
	if rec.Code != http.StatusCreated {
		t.Fatalf("POST: got %d, want 201: %s", rec.Code, rec.Body.String())
	}
	var got v1.RelationCreated
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode: %v: %s", err, rec.Body.String())
	}
	return got
}

func seedRelationCreateFixture(t *testing.T) *App {
	t.Helper()
	app := newTestAppV1(t)
	seedEntity(app, &entity.Entity{ID: "TKT-001", Type: "ticket", Properties: map[string]any{"title": "T"}})
	seedEntity(app, &entity.Entity{ID: "FEAT-001", Type: "feature", Properties: map[string]any{"title": "F1"}})
	seedEntity(app, &entity.Entity{ID: "FEAT-002", Type: "feature", Properties: map[string]any{"title": "F2"}})
	return app
}

func TestV1CreateRelation_Response(t *testing.T) {
	t.Run("plain create answers the edge and its tokens", func(t *testing.T) {
		app := seedRelationCreateFixture(t)
		rec := postRelation(app, "implements", `{"id":"FEAT-001"}`)
		got := decodeRelationCreated(t, rec)
		if got.From != "TKT-001" || got.Type != "implements" || got.To != "FEAT-001" {
			t.Errorf("edge: got %+v", got)
		}
		if got.Meta != nil || got.Warnings != nil {
			t.Errorf("no meta sent, want no meta and no warnings: %+v", got)
		}
		if rec.Header().Get("ETag") == "" {
			t.Error("ETag header missing")
		}
		if want := getVersions(t, app, "TKT-001").Versions.Relations; got.RelationsVersion != want {
			t.Errorf("relations_version %q, GET serves %q", got.RelationsVersion, want)
		}
	})

	t.Run("undeclared meta is created with a warning", func(t *testing.T) {
		app := seedRelationCreateFixture(t)
		got := decodeRelationCreated(t, postRelation(app, "implements", `{"id":"FEAT-001","meta":{"bogus":1}}`))
		if len(got.Warnings) != 1 || got.Warnings[0].Code != "unknown_meta_key" || got.Warnings[0].Path != "/meta/bogus" {
			t.Fatalf("warnings: got %+v", got.Warnings)
		}
	})

	t.Run("relations_version is stale after a further edge", func(t *testing.T) {
		app := seedRelationCreateFixture(t)
		got := decodeRelationCreated(t, postRelation(app, "implements", `{"id":"FEAT-001"}`))
		pre := map[string]any{"relations": got.RelationsVersion}
		decodeRelationCreated(t, postRelation(app, "implements", `{"id":"FEAT-002"}`))
		rec := patchJSON(app, "TKT-001", mustJSON(t, map[string]any{
			"relations":     map[string]any{"implements": map[string]any{"data": []any{}}},
			"preconditions": pre,
		}))
		if rec.Code != http.StatusPreconditionFailed {
			t.Fatalf("stale token: got %d, want 412: %s", rec.Code, rec.Body.String())
		}
	})

	t.Run("fresh relations_version passes a PATCH precondition", func(t *testing.T) {
		app := seedRelationCreateFixture(t)
		got := decodeRelationCreated(t, postRelation(app, "implements", `{"id":"FEAT-001"}`))
		rec := patchJSON(app, "TKT-001", mustJSON(t, map[string]any{
			"relations":     map[string]any{"implements": map[string]any{"data": []any{}}},
			"preconditions": map[string]any{"relations": got.RelationsVersion},
		}))
		if rec.Code != http.StatusOK {
			t.Fatalf("fresh token: got %d, want 200: %s", rec.Code, rec.Body.String())
		}
	})

	t.Run("ETag is accepted as If-Match by the relation PATCH", func(t *testing.T) {
		app := seedRelationCreateFixture(t)
		rec := postRelation(app, "implements", `{"id":"FEAT-001"}`)
		decodeRelationCreated(t, rec)
		req := httptest.NewRequest(http.MethodPatch, "/api/v1/tickets/TKT-001/relations/implements/FEAT-001",
			strings.NewReader(`{"meta":{}}`))
		req.Header.Set("If-Match", rec.Header().Get("ETag"))
		out := httptest.NewRecorder()
		app.write.handleV1UpdateRelation(out, req, "ticket", "TKT-001", "implements", "FEAT-001")
		if out.Code != http.StatusOK {
			t.Fatalf("PATCH with the POST's ETag: got %d, want 200: %s", out.Code, out.Body.String())
		}
	})
	t.Run("ETag is accepted as If-Match by the relation DELETE", func(t *testing.T) {
		app := seedRelationCreateFixture(t)
		rec := postRelation(app, "implements", `{"id":"FEAT-001"}`)
		decodeRelationCreated(t, rec)
		req := httptest.NewRequest(http.MethodDelete, "/api/v1/tickets/TKT-001/relations/implements/FEAT-001", http.NoBody)
		req.Header.Set("If-Match", rec.Header().Get("ETag"))
		out := httptest.NewRecorder()
		app.write.handleV1DeleteRelation(out, req, "ticket", "TKT-001", "implements", "FEAT-001")
		if out.Code != http.StatusNoContent && out.Code != http.StatusOK {
			t.Fatalf("DELETE with the POST's ETag: got %d: %s", out.Code, out.Body.String())
		}
	})

	t.Run("incoming create warns with direction", func(t *testing.T) {
		app := seedRelationCreateFixture(t)
		seedEntity(app, &entity.Entity{ID: "TKT-002", Type: "ticket", Properties: map[string]any{"title": "T2"}})
		before := getVersions(t, app, "TKT-001").Versions.Relations
		rec := postRelation(app, "blocks", `{"id":"TKT-002","direction":"incoming","meta":{"bogus":1}}`)
		got := decodeRelationCreated(t, rec)
		if got.From != "TKT-002" || got.To != "TKT-001" {
			t.Errorf("edge: got %+v", got)
		}
		if len(got.Warnings) != 1 || got.Warnings[0].Direction != "incoming" || got.Warnings[0].Path != "/meta/bogus" {
			t.Errorf("warnings: got %+v", got.Warnings)
		}
		if got.RelationsVersion != before {
			t.Errorf("incoming create changed the path entity's relations token: %q -> %q", before, got.RelationsVersion)
		}
	})

	t.Run("redacted meta is withheld from the response", func(t *testing.T) {
		app := seedRelationCreateFixture(t)
		setTestResolver(t, app, hiddenSecretMetaResolver{fakeResolver{rv: RelationVerdicts{Types: map[string]RelationVerdict{
			"implements": {Creatable: true, Removable: true},
		}}}})
		got := decodeRelationCreated(t, postRelation(app, "implements", `{"id":"FEAT-001","meta":{"secret":1}}`))
		if _, ok := got.Meta["secret"]; ok {
			t.Errorf("hidden meta served: %+v", got.Meta)
		}
	})
}

// TestV1IncomingRelationWrite_JudgesMetaOnSource: an incoming PATCH or DELETE
// judges meta and If-Match on the edge's source, like the incoming read and
// create, never on the path entity it is addressed through (BUG-0AT37VX).
func TestV1IncomingRelationWrite_JudgesMetaOnSource(t *testing.T) {
	setup := func(t *testing.T) (*App, string) {
		t.Helper()
		app := seedRelationCreateFixture(t)
		seedEntity(app, &entity.Entity{ID: "TKT-002", Type: "ticket", Properties: map[string]any{"title": "T2"}})
		setTestResolver(t, app, sourceSecretMetaResolver{hideOn: "TKT-002", fakeResolver: fakeResolver{
			rv: RelationVerdicts{Types: map[string]RelationVerdict{"blocks": {Creatable: true, Removable: true}}},
		}})
		rec := postRelation(app, "blocks", `{"id":"TKT-002","direction":"incoming","meta":{"secret":"s"}}`)
		got := decodeRelationCreated(t, rec)
		if _, leaked := got.Meta["secret"]; leaked {
			t.Fatalf("create served meta hidden on the source: %v", got.Meta)
		}
		return app, rec.Header().Get("ETag")
	}
	incoming := func(method, body, etag string) *http.Request {
		req := httptest.NewRequest(method, "/api/v1/tickets/TKT-001/relations/blocks/TKT-002?direction=incoming",
			strings.NewReader(body))
		req.Header.Set("If-Match", etag)
		return req
	}

	t.Run("PATCH serves the source's view and accepts its ETag", func(t *testing.T) {
		app, etag := setup(t)
		out := httptest.NewRecorder()
		app.write.handleV1UpdateRelation(out, incoming(http.MethodPatch, `{"direction":"incoming","meta":{}}`, etag),
			"ticket", "TKT-001", "blocks", "TKT-002")
		if out.Code != http.StatusOK {
			t.Fatalf("PATCH: got %d, want 200: %s", out.Code, out.Body.String())
		}
		if strings.Contains(out.Body.String(), "secret") {
			t.Errorf("PATCH served meta hidden on the source: %s", out.Body.String())
		}
		if out.Header().Get("ETag") != etag {
			t.Errorf("PATCH ETag %q, want the create's %q", out.Header().Get("ETag"), etag)
		}
	})

	t.Run("DELETE accepts the source's ETag", func(t *testing.T) {
		app, etag := setup(t)
		out := httptest.NewRecorder()
		app.write.handleV1DeleteRelation(out, incoming(http.MethodDelete, "", etag),
			"ticket", "TKT-001", "blocks", "TKT-002")
		if out.Code != http.StatusNoContent && out.Code != http.StatusOK {
			t.Fatalf("DELETE: got %d: %s", out.Code, out.Body.String())
		}
	})
}
