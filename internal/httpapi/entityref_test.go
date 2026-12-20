package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/Sourcehaven-BV/rela/internal/acl"
	"github.com/Sourcehaven-BV/rela/internal/appbuild"
	"github.com/Sourcehaven-BV/rela/internal/appbuild/appbuildtest"
	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/metamodel"
	"github.com/Sourcehaven-BV/rela/internal/principal"
	"github.com/Sourcehaven-BV/rela/internal/project"
	storage "github.com/Sourcehaven-BV/rela/internal/storage/raw"
	"github.com/Sourcehaven-BV/rela/internal/store"
	v1 "github.com/Sourcehaven-BV/rela/pkg/apiwire/v1"
)

// The face is part of the address, exactly as the id is (TKT-SLFURL).
//
// A faced response advertises `_self: /api/v1/policys/POL-1@published`, and
// the write path has accepted that spelling since BUG-Y0GNSB — but the read
// path treated the whole string as an id, so under a configured
// `default_world` (the documented ISMS setup) the server's own `_self` 404'd
// on a GET. A client following `_self` broke on the read, and no form could
// ever open a face. These tests pin the contract that closes it:
//
//   - `ID@face` reads the named row literally under EVERY world;
//   - a faced type has no bare address at all (BUG-HC6I2T), so every one of
//     its rows is reached by name and an unsuffixed id names none of them;
//   - a PATCH or DELETE addressed to a face touches that face only;
//   - the row gate keys on the bare id and the face gate on the face, so a
//     `type@face` grant withholds exactly what it withheld before.

// facedMeta declares `policy` with a draft and a published face, an
// identity-scoped `implements` and a content-scoped `cites` relation to
// `feature`, so a PATCH can be tested against both scopes.
func facedMeta(t *testing.T) *metamodel.Metamodel {
	t.Helper()
	// Parsed from YAML rather than built as a literal so the loader's derived
	// indexes (the inverse-name map resolveDirection consults) exist, exactly
	// as in production.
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
  implements:
    from: [policy]
    to: [feature]
  # A FACED head: the target is named by bare id and has no zero-face row.
  governs:
    from: [feature]
    to: [policy]
  cites:
    from: [policy]
    to: [feature]
    scope: content
    # An explicit inverse so a test can reconcile this edge from the TARGET
    # side, where the tail belongs to the source's face rather than to the
    # addressed entity.
    inverse: { id: cited-by }
  # SYMMETRIC and content-scoped, with an inverse spelling: the inverse key
  # still makes the addressed entity the TAIL, so a faced PATCH must resolve
  # it to the addressed face like the canonical name (BUG-64MU2Q).
  relates-to:
    from: [policy]
    to: [policy]
    scope: content
    symmetric: true
    inverse: { id: related-from }
`))
	if err != nil {
		t.Fatalf("parse metamodel: %v", err)
	}
	return m
}

// policyPublishedScope is `select: published, otherwise: exclude` for policy — the
// public-world shape, under which a bare `POL-1` resolves AWAY from the draft.
func policyPublishedScope() store.WorldScope {
	return store.NewWorldScope(map[string]store.TypeResolution{
		"policy": {Chain: []entity.Face{entity.Face("published")}, Fallback: store.FallbackExclude},
	})
}

// facedApp builds an App over facedMeta with `default_world: published`
// configured, so a bare request lands in the world that hides drafts — the
// exact deployment shape under which `_self` used to 404. When d is non-nil
// the manager and the affordance service authorize against it.
func facedApp(t *testing.T, d func(st store.Store) *acl.Declarative) (*App, *acl.Declarative) {
	t.Helper()
	return facedAppWith(t, facedMeta(t), policyPublishedScope(), d)
}

// facedAppWith is facedApp over meta, with world as the configured default
// world.
func facedAppWith(
	t *testing.T, meta *metamodel.Metamodel, world store.WorldScope, d func(st store.Store) *acl.Declarative,
) (*App, *acl.Declarative) {
	t.Helper()
	fs := storage.NewMemFS()
	paths := &project.Context{Root: "/project", CacheDir: "/project/.rela"}
	if err := fs.MkdirAll(paths.CacheDir, 0o755); err != nil {
		t.Fatal(err)
	}
	bootstrap := appbuildtest.New(meta, appbuildtest.WithFS(fs, paths))
	st := bootstrap.Store()
	seedPolicyFaces(t, st)

	cfg := &Config{}
	cfg.App.DefaultWorld = "published"
	opts := []appbuildtest.Option{appbuildtest.WithFS(fs, paths), appbuildtest.WithStore(st)}
	var decl *acl.Declarative
	if d != nil {
		decl = d(st)
		opts = append(opts, appbuildtest.WithDeclarative(decl))
	}
	svc := appbuildtest.New(meta, opts...)
	app := newAppFromParts(&Config{}, nil, newFixture())
	rebindApp(app, fs, paths, svc)
	if decl != nil {
		setTestACL(t, app, decl)
	}
	app.schema.Publish(&Schema{Cfg: cfg, Meta: meta})
	app.setWorlds(fixedWorlds{scope: world})
	// Neighbor resolution wired as production does (rela-server main): the
	// face-scoped edge seam the write response now uses falls back to the
	// bare-id UNION without it, which is the mixed-face shape under test.
	if err := SetWorldNeighbors(app, st, appbuild.RelationScopes(svc)); err != nil {
		t.Fatal(err)
	}
	return app, decl
}

func seedPolicyFaces(t *testing.T, st store.Store) {
	t.Helper()
	ctx := context.Background()
	for _, e := range []*entity.Entity{
		// `policy` declares faces, so it stores NO row at the zero
		// coordinate: the draft lives at `draft` like any other face.
		{ID: "POL-1", Type: "policy", Face: "draft", Properties: map[string]any{"title": "DRAFT TEXT"}},
		{ID: "POL-1", Type: "policy", Face: "published", Properties: map[string]any{"title": "PUBLISHED TEXT"}},
		{ID: "FEAT-1", Type: "feature", Properties: map[string]any{"title": "f"}},
	} {
		if err := st.CreateEntity(ctx, e); err != nil {
			t.Fatalf("seed %s@%q: %v", e.ID, e.Face, err)
		}
	}
}

// getRouted performs a GET through the real router, so attachWorld applies
// the configured default world exactly as it does for a browser or curl.
func getRouted(t *testing.T, app *App, path string) (status int, got v1.Entity, body string) {
	t.Helper()
	rec := httptest.NewRecorder()
	app.NewRouter().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, http.NoBody))
	if rec.Code == http.StatusOK {
		if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
			t.Fatalf("GET %s: decode: %v (body %s)", path, err, rec.Body)
		}
	}
	return rec.Code, got, rec.Body.String()
}

func TestIsExplicitAddress(t *testing.T) {
	for _, tc := range []struct {
		raw  string
		want bool
	}{
		// An unsuffixed id names the zero coordinate: the world resolves it.
		{"POL-1", false},
		{"POL-1@published", true},
		// No face is privileged: `draft` is a coordinate like `published`.
		{"POL-1@draft", true},
		// An undeclared name is taken as it is spelled.
		{"POL-1@nope", true},
		// A malformed address names no face.
		{"POL-1@@", false},
		{"POL-1@Published", false},
		{"POL-1@a@b", false},
		{"not an id", false},
	} {
		t.Run(tc.raw, func(t *testing.T) {
			if got := isExplicitAddress(tc.raw); got != tc.want {
				t.Errorf("isExplicitAddress(%q) = %v, want %v", tc.raw, got, tc.want)
			}
		})
	}
}

// TestFacedAddress_GetServesTheNamedFaceUnderAnyWorld is the acceptance test
// for TKT-SLFURL: the address the server hands out in `_self` reads back the
// row it names, under the configured world and under the default one alike.
func TestFacedAddress_GetServesTheNamedFaceUnderAnyWorld(t *testing.T) {
	app, _ := facedApp(t, nil)

	// The world does what it did: a bare id resolves to the published face.
	code, bare, body := getRouted(t, app, "/api/v1/policys/POL-1")
	if code != http.StatusOK || bare.Properties["title"] != "PUBLISHED TEXT" {
		t.Fatalf("precondition: bare id under default_world=published serves the "+
			"published face; got %d %s", code, body)
	}
	if bare.Self != "/api/v1/policys/POL-1@published" {
		t.Fatalf("precondition: _self names the published row; got %q", bare.Self)
	}

	for _, tc := range []struct {
		path, title, self, face string
	}{
		// The row `_self` names, under the world that used to 404 it.
		{"/api/v1/policys/POL-1@published", "PUBLISHED TEXT", "/api/v1/policys/POL-1@published", "published"},
		// The draft is literal too, even though the world resolves the
		// unsuffixed id away from it. `_self` names the row that was
		// served, so it round-trips to the same face.
		{"/api/v1/policys/POL-1@draft", "DRAFT TEXT", "/api/v1/policys/POL-1@draft", "draft"},
		// Both spellings under the explicit default world too.
		{"/api/v1/policys/POL-1@published?world=default", "PUBLISHED TEXT", "/api/v1/policys/POL-1@published", "published"},
		{"/api/v1/policys/POL-1@draft?world=default", "DRAFT TEXT", "/api/v1/policys/POL-1@draft", "draft"},
	} {
		code, got, body := getRouted(t, app, tc.path)
		if code != http.StatusOK {
			t.Errorf("GET %s = %d, want 200 (%s)", tc.path, code, body)
			continue
		}
		if got.Properties["title"] != tc.title {
			t.Errorf("GET %s served %v, want %q", tc.path, got.Properties["title"], tc.title)
		}
		if got.Self != tc.self {
			t.Errorf("GET %s: _self = %q, want %q (it must round-trip)", tc.path, got.Self, tc.self)
		}
		if got.World == nil || got.World.Via != ruleUnscoped || got.World.Face != tc.face {
			t.Errorf("GET %s: _world = %+v, want via=unscoped face=%s — an addressed "+
				"face was not resolved by the world, and labeling it by the chain "+
				"position it happens to hold would badge a page the reader navigated "+
				"to on purpose", tc.path, got.World, tc.face)
		}
	}

	// `_faces` carries an address per face, so a client links to a face
	// without deriving which world leads with it.
	_, got, _ := getRouted(t, app, "/api/v1/policys/POL-1@published")
	if got.Faces == nil || len(*got.Faces) != 1 || (*got.Faces)[0].Ref != "POL-1@draft" {
		t.Errorf("_faces on the published row should offer the draft at its explicit "+
			"address POL-1@draft; got %+v", got.Faces)
	}
	_, got, _ = getRouted(t, app, "/api/v1/policys/POL-1@draft")
	if got.Faces == nil || len(*got.Faces) != 1 || (*got.Faces)[0].Ref != "POL-1@published" {
		t.Errorf("_faces on the draft should offer POL-1@published; got %+v", got.Faces)
	}
}

func TestFacedAddress_RejectsWhatCannotNameARow(t *testing.T) {
	app, _ := facedApp(t, nil)
	for _, path := range []string{
		"/api/v1/policys/POL-1@nope",      // no such face on this entity
		"/api/v1/policys/POL-1@Published", // grammar: uppercase
		"/api/v1/policys/POL-1@@",         // grammar: empty face
		"/api/v1/policys/POL-9@published", // no such entity
	} {
		code, _, body := getRouted(t, app, path)
		if code != http.StatusNotFound {
			t.Errorf("GET %s = %d, want 404 (%s)", path, code, body)
		}
		// One body for every miss, so a malformed address discloses nothing a
		// missing row does not.
		if !strings.Contains(body, entityNotFoundTitle) {
			t.Errorf("GET %s: body %q must be the uniform not-found", path, body)
		}
	}
}

// The `_views` surface is what the SPA's detail page reads, so it must accept
// the same addresses the entity route does.
func TestFacedAddress_ViewServesTheNamedFace(t *testing.T) {
	app, _ := facedApp(t, nil)
	for _, tc := range []struct{ path, title, self string }{
		{"/api/v1/_views/policy/POL-1@draft", "DRAFT TEXT", "/api/v1/policys/POL-1@draft"},
		{"/api/v1/_views/policy/POL-1@published", "PUBLISHED TEXT", "/api/v1/policys/POL-1@published"},
		{"/api/v1/_views/policy/POL-1@published?world=default", "PUBLISHED TEXT", "/api/v1/policys/POL-1@published"},
	} {
		rec := viewRecord(t, app, tc.path)
		if rec.Code != http.StatusOK {
			t.Errorf("GET %s = %d, want 200 (%s)", tc.path, rec.Code, rec.Body)
			continue
		}
		var resp v1.ViewResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
			t.Fatalf("decode: %v", err)
		}
		if resp.Entry.Properties["title"] != tc.title {
			t.Errorf("GET %s: entry title %v, want %q", tc.path, resp.Entry.Properties["title"], tc.title)
		}
		if resp.Entry.Self != tc.self {
			t.Errorf("GET %s: entry _self %q, want %q", tc.path, resp.Entry.Self, tc.self)
		}
		if resp.WorldAbsent {
			t.Errorf("GET %s: an explicitly addressed face is never 'absent from the world'", tc.path)
		}
	}
	if rec := viewRecord(t, app, "/api/v1/_views/policy/POL-1@nope"); rec.Code == http.StatusOK {
		t.Errorf("a face that does not exist must not render; got %d %s", rec.Code, rec.Body)
	}
}

// TestFacedAddress_PatchWritesTheNamedFace pins that the address, not the
// world, is what a write means — and that the one thing a face address cannot
// carry (a content-scoped edge) is refused rather than attached to the wrong
// tail.
func TestFacedAddress_PatchWritesTheNamedFace(t *testing.T) {
	app, d := facedApp(t, func(st store.Store) *acl.Declarative {
		return mustNewACL(t, &acl.Policy{
			Roles: map[string]acl.RoleDef{"editor": {
				// Both faces by NAME: a bare `policy` grant covers only the
				// zero coordinate, which a faced type stores no row at.
				//
				// Create carries the faces too, because a content-scoped
				// relation write authorizes against the SOURCE's face
				// (BUG-64MU2Q) and `*` grants only the default one.
				Read:   []string{"*"},
				Create: []string{"*", "policy@draft", "policy@published"},
				Update: []string{"policy@draft", "policy@published"},
			}},
			Assignments: map[string]string{"bob": "editor"},
		}, st)
	})
	ctx := context.Background()
	bob := principal.With(ctx, principal.Principal{User: "bob", Tool: principal.ToolDataEntry})

	rec := patchEntityAs(bob, t, app, d, "policy", "policys", "POL-1@published",
		`{"properties":{"title":"PUBLISHED v2"}}`, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("PATCH POL-1@published = %d, want 200 (%s)", rec.Code, rec.Body)
	}
	var got v1.Entity
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.Self != "/api/v1/policys/POL-1@published" {
		t.Errorf("PATCH response _self = %q, want the face that was written", got.Self)
	}
	pub, err := app.store.GetEntity(ctx, entity.Ref{ID: "POL-1", Face: "published"})
	if err != nil || pub.Properties["title"] != "PUBLISHED v2" {
		t.Errorf("published face after PATCH: %v %v, want PUBLISHED v2", pub, err)
	}
	draft, err := app.store.GetEntity(ctx, entity.Ref{ID: "POL-1", Face: "draft"})
	if err != nil || draft.Properties["title"] != "DRAFT TEXT" {
		t.Errorf("the draft must be untouched by a write to the published face; got %v %v", draft, err)
	}

	// The draft is addressed and written by name, like every other face.
	rec = patchEntityAs(bob, t, app, d, "policy", "policys", "POL-1@draft",
		`{"properties":{"title":"DRAFT v2"}}`, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("PATCH POL-1@draft = %d, want 200 (%s)", rec.Code, rec.Body)
	}
	if draft, _ = app.store.GetEntity(ctx, entity.Ref{ID: "POL-1", Face: "draft"}); draft.Properties["title"] != "DRAFT v2" {
		t.Errorf("POL-1@draft must write the draft row; got %v", draft.Properties["title"])
	}

	// A content-scoped edge attaches to the ADDRESSED face's tail and is
	// written there (BUG-64MU2Q). This used to be refused with a 422 whose
	// advice — "edit it on the bare face" — named an address a faced type
	// does not have, so the edge was unwritable from any client.
	rec = patchEntityAs(bob, t, app, d, "policy", "policys", "POL-1@published",
		`{"relations":{"cites":{"data":[{"type":"feature","id":"FEAT-1"}]}}}`, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("a content-scoped relation through a face address = %d %s, want 200", rec.Code, rec.Body)
	}
	assertEdgeTail(ctx, t, app, "POL-1", "published", "cites", "FEAT-1")
	// ...and nowhere else. An edge on the zero coordinate would be the
	// wrong-face write the address grammar exists to prevent, and would be
	// invisible to the published face that asked for it.
	assertNoEdgeTail(ctx, t, app, "POL-1", "", "cites", "FEAT-1")
	assertNoEdgeTail(ctx, t, app, "POL-1", "draft", "cites", "FEAT-1")
	// A SYMMETRIC content-scoped relation spelled by its INVERSE name still
	// tails at this address — resolveDirection maps it back to outgoing — so
	// the tail must be computed the way the writer resolves the key, not from
	// the body key's spelling. The refusal this replaced got that right; the
	// write has to as well.
	rec = patchEntityAs(bob, t, app, d, "policy", "policys", "POL-1@published",
		`{"relations":{"related-from":{"data":[{"type":"policy","id":"POL-1"}]}}}`, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("a symmetric content-scoped relation via its inverse key = %d %s, want 200",
			rec.Code, rec.Body)
	}
	assertEdgeTail(ctx, t, app, "POL-1", "published", "relates-to", "POL-1")
	assertNoEdgeTail(ctx, t, app, "POL-1", "", "relates-to", "POL-1")
	// An identity-scoped edge is entity-level: the same edge from every face.
	rec = patchEntityAs(bob, t, app, d, "policy", "policys", "POL-1@published",
		`{"relations":{"implements":{"data":[{"type":"feature","id":"FEAT-1"}]}}}`, nil)
	if rec.Code != http.StatusOK {
		t.Errorf("an identity-scoped relation through a face address = %d %s, want 200", rec.Code, rec.Body)
	}
	// The response describes the row that was written: the published face's
	// own edges, not the union of every tail's. The edge seeded below tails
	// at the DRAFT and points somewhere the published face does not, so it
	// must not appear beside the published one.
	if err := app.store.CreateEntity(ctx, &entity.Entity{
		ID: "FEAT-2", Type: "feature", Properties: map[string]any{"title": "f2"},
	}); err != nil {
		t.Fatalf("seed draft-only target: %v", err)
	}
	if _, err := app.store.CreateRelation(ctx, entity.RelationKey{From: "POL-1", FromFace: "draft", Type: "cites", To: "FEAT-2"}, &store.RelationData{}); err != nil {
		t.Fatalf("seed draft-tailed edge: %v", err)
	}
	rec = patchEntityAs(bob, t, app, d, "policy", "policys", "POL-1@published",
		`{"properties":{"title":"PUBLISHED v3"}}`, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("PATCH = %d %s", rec.Code, rec.Body)
	}
	var after v1.Entity
	if err := json.Unmarshal(rec.Body.Bytes(), &after); err != nil {
		t.Fatal(err)
	}
	if slices.Contains(after.Relations["cites"], "FEAT-2") {
		t.Errorf("the PATCH response for the published face carried the DRAFT face's "+
			"content-scoped edge: %v", after.Relations)
	}
	// The published face's own content-scoped edge is still there — the
	// response is face-scoped, not edge-less.
	if !slices.Contains(after.Relations["cites"], "FEAT-1") {
		t.Errorf("the PATCH response dropped the published face's OWN content-scoped "+
			"edge: %v", after.Relations)
	}
}

// TestFacedAddress_WritesDenyAsNotFound: a face the principal may not read
// answers a write with the same 404 a missing face does — never a 403 that
// confirms the face exists.
func TestFacedAddress_WritesDenyAsNotFound(t *testing.T) {
	app, d := facedApp(t, func(st store.Store) *acl.Declarative {
		return mustNewACL(t, &acl.Policy{
			Roles: map[string]acl.RoleDef{"published-only": {
				Read: []string{"policy@published", "feature"}, Update: []string{"policy@published"},
				Delete: []string{"policy@published"},
			}},
			Assignments: map[string]string{"alice": "published-only"},
		}, st)
	})
	alice := principal.With(context.Background(), principal.Principal{User: "alice", Tool: principal.ToolDataEntry})

	// Control: the granted face is writable.
	if rec := patchEntityAs(alice, t, app, d, "policy", "policys", "POL-1@published",
		`{"properties":{"title":"x"}}`, nil); rec.Code != http.StatusOK {
		t.Fatalf("control PATCH on the granted face = %d %s", rec.Code, rec.Body)
	}
	for _, tc := range []struct{ name, exists, absent string }{
		{"PATCH", "POL-1@draft", "POL-1@nope"},
		{"DELETE", "POL-1@draft", "POL-1@nope"},
	} {
		do := func(id string) *httptest.ResponseRecorder {
			if tc.name == "PATCH" {
				return patchEntityAs(alice, t, app, d, "policy", "policys", id, `{"properties":{"title":"x"}}`, nil)
			}
			return deleteEntityAs(alice, t, app, d, "policy", "policys", id)
		}
		existing, missing := do(tc.exists), do(tc.absent)
		if existing.Code != http.StatusNotFound {
			t.Errorf("%s on a denied-but-existing face = %d, want 404 (%s)", tc.name, existing.Code, existing.Body)
		}
		// The problem body echoes the request path in `instance`; every
		// other field must agree, or the difference is the oracle.
		if problemShape(t, existing.Body.Bytes()) != problemShape(t, missing.Body.Bytes()) {
			t.Errorf("%s: denied face body %q differs from missing face body %q — an existence oracle",
				tc.name, existing.Body, missing.Body)
		}
	}
	if _, err := app.store.GetEntity(context.Background(), entity.Ref{ID: "POL-1", Face: "draft"}); err != nil {
		t.Errorf("the denied delete must not have removed the draft: %v", err)
	}
}

// TestFacedAddress_DeleteRemovesOnlyTheFace: DELETE `ID@face` is the unpublish
// the address grammar makes expressible, authorized on the face it removes.
//
// A grant is per-face and a BARE type grant covers only the zero coordinate
// (acl.GrantsVerbOnState), which a faced type never stores a row at — so
// alice's `policy` grant reaches neither face here. That is the point of the
// pairing below: she is the principal who may delete nothing, bob the one
// granted both faces by name.
func TestFacedAddress_DeleteRemovesOnlyTheFace(t *testing.T) {
	app, d := facedApp(t, func(st store.Store) *acl.Declarative {
		return mustNewACL(t, &acl.Policy{
			Roles: map[string]acl.RoleDef{
				"drafter":   {Read: []string{"*"}, Delete: []string{"policy@draft"}},
				"publisher": {Read: []string{"*"}, Delete: []string{"policy@draft", "policy@published"}},
			},
			Assignments: map[string]string{"alice": "drafter", "bob": "publisher"},
		}, st)
	})
	ctx := context.Background()
	alice := principal.With(ctx, principal.Principal{User: "alice", Tool: principal.ToolDataEntry})
	bob := principal.With(ctx, principal.Principal{User: "bob", Tool: principal.ToolDataEntry})

	// The affordance and the write agree: alice's draft-only grant does not
	// cover the published face, and the map says so before she tries.
	rec := getEntityAs(alice, t, app, d, "policy", "policys", "POL-1@published", "")
	var got v1.Entity
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode: %v (%d %s)", err, rec.Code, rec.Body)
	}
	if got.Actions["delete"] {
		t.Errorf("_actions.delete on the published face must be false for a draft-only grant")
	}
	if rec = deleteEntityAs(alice, t, app, d, "policy", "policys", "POL-1@published"); rec.Code != http.StatusForbidden {
		t.Errorf("DELETE POL-1@published with a draft-only grant = %d, want 403", rec.Code)
	}
	if _, err := app.store.GetEntity(ctx, entity.Ref{ID: "POL-1", Face: "published"}); err != nil {
		t.Fatalf("the denied delete must not have removed the face: %v", err)
	}

	if rec = deleteEntityAs(bob, t, app, d, "policy", "policys", "POL-1@published"); rec.Code != http.StatusNoContent {
		t.Fatalf("DELETE POL-1@published = %d, want 204 (%s)", rec.Code, rec.Body)
	}
	if _, err := app.store.GetEntity(ctx, entity.Ref{ID: "POL-1", Face: "published"}); err == nil {
		t.Errorf("the published face must be gone")
	}
	// The claim the whole test is named for: removing one face leaves the
	// entity's other faces standing.
	if _, err := app.store.GetEntity(ctx, entity.Ref{ID: "POL-1", Face: "draft"}); err != nil {
		t.Errorf("deleting a face must leave the entity's other faces standing: %v", err)
	}
	if rec = deleteEntityAs(bob, t, app, d, "policy", "policys", "POL-1@published"); rec.Code != http.StatusNotFound {
		t.Errorf("a second DELETE of the removed face = %d, want 404", rec.Code)
	}

	// The draft is a face like any other: its DELETE removes that row and no
	// more. With the published face already gone the entity has no rows left,
	// but nothing here addressed the entity — only its last face.
	if rec = deleteEntityAs(bob, t, app, d, "policy", "policys", "POL-1@draft"); rec.Code != http.StatusNoContent {
		t.Fatalf("DELETE POL-1@draft = %d, want 204 (%s)", rec.Code, rec.Body)
	}
	if _, err := app.store.GetEntity(ctx, entity.Ref{ID: "POL-1", Face: "draft"}); err == nil {
		t.Errorf("the draft face must be gone")
	}
}

// problemShape renders a problem+json body without its `instance` (which
// echoes the request path) so two responses can be compared for sameness.
func problemShape(t *testing.T, body []byte) string {
	t.Helper()
	var p map[string]any
	if err := json.Unmarshal(body, &p); err != nil {
		t.Fatalf("decode problem body %q: %v", body, err)
	}
	delete(p, "instance")
	out, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	return string(out)
}

// TestFacedAddress_DeniedWorldStillBlocks: a principal who may not select a
// world cannot reach a face in it by spelling the address — the entity route
// answers the uniform not-found, and the entity view answers exactly what it
// answers a bare id: the world-absent page over the BARE face, never the
// addressed one.
func TestFacedAddress_DeniedWorldStillBlocks(t *testing.T) {
	app, d := facedApp(t, func(st store.Store) *acl.Declarative {
		// Reads everything, but holds no `world:published` grant.
		return mustNewACL(t, &acl.Policy{
			Roles:       map[string]acl.RoleDef{"reader": {Read: []string{"*"}}},
			Assignments: map[string]string{"alice": "reader"},
		}, st)
	})
	setTestACL(t, app, d)
	// The router is what binds the world handle, so these go through it; its
	// stamper replaces the ctx principal, so identity arrives the way
	// production supplies it.
	app.SetPrincipalResolver(func(*http.Request) principal.Principal {
		return principal.Principal{User: "alice", Tool: principal.ToolDataEntry}
	})
	get := func(path string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		app.NewRouter().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, http.NoBody))
		return rec
	}
	if rec := get("/api/v1/policys/POL-1@published?world=default"); rec.Code != http.StatusOK {
		t.Fatalf("control: the address reads under a world alice may select; got %d %s", rec.Code, rec.Body)
	}
	if rec := get("/api/v1/policys/POL-1@published?world=published"); rec.Code != http.StatusNotFound {
		t.Errorf("an address under a DENIED world = %d, want 404 (%s)", rec.Code, rec.Body)
	}
	rec := get("/api/v1/_views/policy/POL-1@published?world=published")
	if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), "PUBLISHED TEXT") {
		t.Errorf("the view under a denied world must answer as for a bare id — the absent page "+
			"over the bare face — never the addressed face; got %d %s", rec.Code, rec.Body)
	}
}

// TestFacedAddress_FaceGateStillHolds: spelling the face does not widen a
// `type@face` read grant, and a denied face reads as a missing one.
func TestFacedAddress_FaceGateStillHolds(t *testing.T) {
	app, d := facedApp(t, func(st store.Store) *acl.Declarative {
		return mustNewACL(t, &acl.Policy{
			Roles:       map[string]acl.RoleDef{"reader": {Read: []string{"policy@published", "feature"}}},
			Assignments: map[string]string{"alice": "reader"},
		}, st)
	})
	alice := principal.With(context.Background(), principal.Principal{User: "alice", Tool: principal.ToolDataEntry})

	if rec := getEntityAs(alice, t, app, d, "policy", "policys", "POL-1@published", ""); rec.Code != http.StatusOK {
		t.Fatalf("control: the granted face reads; got %d %s", rec.Code, rec.Body)
	}
	rec := getEntityAs(alice, t, app, d, "policy", "policys", "POL-1@draft", "")
	if rec.Code != http.StatusNotFound || strings.Contains(rec.Body.String(), "DRAFT TEXT") {
		t.Errorf("the draft is withheld from a policy@published reader however it is "+
			"spelled; got %d %s", rec.Code, rec.Body)
	}
}

// edgeTails returns the tail faces of every stored edge on this triple.
// Queried by BARE id — deliberately unfiltered — so an assertion sees where
// an edge actually landed rather than only where it was expected.
func edgeTails(
	ctx context.Context, t *testing.T, app *App, from, relType, to string,
) []entity.Face {
	t.Helper()
	var tails []entity.Face
	for rel, err := range app.store.ListRelations(ctx, store.RelationQuery{
		From: from, Type: relType, To: to,
	}) {
		if err != nil {
			t.Fatalf("list %s--%s->%s: %v", from, relType, to, err)
		}
		tails = append(tails, rel.FromFace)
	}
	return tails
}

// assertEdgeTail fails unless the triple has an edge tailed at face.
//
//nolint:unparam // the signature mirrors assertNoEdgeTail; see there.
func assertEdgeTail(
	ctx context.Context, t *testing.T, app *App, from string, face entity.Face, relType, to string,
) {
	t.Helper()
	tails := edgeTails(ctx, t, app, from, relType, to)
	if slices.Contains(tails, face) {
		return
	}
	t.Errorf("%s--%s->%s: no edge tailed at %q; stored tails are %q",
		from, relType, to, face, tails)
}

// assertNoEdgeTail fails if the triple has an edge tailed at face. The
// negative matters as much as the positive: a faced write that also lands on
// the zero coordinate is misfiled, not merely redundant.
//
// The pair's signatures mirror each other because they are read together at
// every call site; narrowing one would make the positive and negative
// assertions look like different operations.
//
//nolint:unparam // the signature mirrors assertEdgeTail, as described above.
func assertNoEdgeTail(
	ctx context.Context, t *testing.T, app *App, from string, face entity.Face, relType, to string,
) {
	t.Helper()
	tails := edgeTails(ctx, t, app, from, relType, to)
	if slices.Contains(tails, face) {
		t.Errorf("%s--%s->%s: an edge is tailed at %q, which does not own it; stored tails are %q",
			from, relType, to, face, tails)
	}
}

// TestFacedAddress_IncomingEdgeAddressedByItsOwnTail: an edge reconciled from
// the PEER's side tails at the source's face, which the peer's request does
// not name. Addressing it by a tail derived from the request instead of from
// the edge deletes a different edge — or, as here, none at all, failing a
// legitimate request with a 500 while the link survives (BUG-64MU2Q review).
func TestFacedAddress_IncomingEdgeAddressedByItsOwnTail(t *testing.T) {
	app, d := facedApp(t, func(st store.Store) *acl.Declarative {
		return mustNewACL(t, &acl.Policy{
			Roles: map[string]acl.RoleDef{"editor": {
				Read:   []string{"*"},
				Create: []string{"*", "policy@draft", "policy@published"},
				Update: []string{"*", "policy@draft", "policy@published"},
				Delete: []string{"*", "policy@draft", "policy@published"},
			}},
			Assignments: map[string]string{"bob": "editor"},
		}, st)
	})
	ctx := context.Background()
	bob := principal.With(ctx, principal.Principal{User: "bob", Tool: principal.ToolDataEntry})

	// A content-scoped edge tailed at the DRAFT face.
	if _, err := app.store.CreateRelation(ctx, entity.RelationKey{From: "POL-1", FromFace: "draft", Type: "cites", To: "FEAT-1"}, &store.RelationData{}); err != nil {
		t.Fatalf("seed draft-tailed edge: %v", err)
	}

	// Clear it from the TARGET's side. FEAT-1 is faceless and names no face,
	// but the edge it is clearing tails at POL-1@draft.
	rec := patchEntityAs(bob, t, app, d, "feature", "features", "FEAT-1",
		`{"relations":{"cited-by":{"data":[]}}}`, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("clearing a faced edge from the target side = %d %s, want 200",
			rec.Code, rec.Body)
	}
	assertNoEdgeTail(ctx, t, app, "POL-1", "draft", "cites", "FEAT-1")
}

// TestFacedAddress_RelationsSubTreeReachesItsOwnTail is the BUG-VFHUWO
// acceptance test: the `/{plural}/{id}/relations` sub-tree must resolve a
// faced address and serve THAT face's edges.
//
// Before the fix these handlers passed the raw path segment to
// `store.GetEntity`, which is the bare id by contract. On pgstore a faced
// address matched no row, so the whole sub-tree 404'd for a type that
// declares faces — and the bare id 404s too, because such a type stores
// nothing at the zero coordinate. There was no address that worked.
//
// This asserts on WHICH EDGES come back, not merely on a 200. memstore keys
// its index on FormatStateRef, so a suffixed id resolves there by accident
// and a status-code assertion passes against the broken code — the property
// that hid this defect through three separate bugs.
func TestFacedAddress_RelationsSubTreeReachesItsOwnTail(t *testing.T) {
	app, d := facedApp(t, func(st store.Store) *acl.Declarative {
		return mustNewACL(t, &acl.Policy{
			Roles: map[string]acl.RoleDef{"editor": {
				Read:   []string{"*"},
				Create: []string{"*", "policy@draft", "policy@published"},
				Update: []string{"*", "policy@draft", "policy@published"},
				Delete: []string{"*", "policy@draft", "policy@published"},
			}},
			Assignments: map[string]string{"bob": "editor"},
		}, st)
	})
	ctx := context.Background()
	bob := principal.With(ctx, principal.Principal{User: "bob", Tool: principal.ToolDataEntry})

	// One target per face, so "which edges came back" distinguishes the tails.
	for _, id := range []string{"FEAT-DRAFT", "FEAT-PUB"} {
		if err := app.store.CreateEntity(ctx, &entity.Entity{
			ID: id, Type: "feature", Properties: map[string]any{"title": id},
		}); err != nil {
			t.Fatalf("seed %s: %v", id, err)
		}
	}
	if _, err := app.store.CreateRelation(ctx, entity.RelationKey{From: "POL-1", FromFace: "draft", Type: "cites", To: "FEAT-DRAFT"}, &store.RelationData{}); err != nil {
		t.Fatalf("seed draft-tailed edge: %v", err)
	}
	if _, err := app.store.CreateRelation(ctx, entity.RelationKey{From: "POL-1", FromFace: "published", Type: "cites", To: "FEAT-PUB"}, &store.RelationData{}); err != nil {
		t.Fatalf("seed published-tailed edge: %v", err)
	}

	targetsFor := func(addr string) []string {
		t.Helper()
		req := httptest.NewRequest(http.MethodGet, "/api/v1/policys/"+addr+"/relations", http.NoBody)
		req = req.WithContext(gateCtxFor(bob, t, d))
		rec := httptest.NewRecorder()
		app.handleV1DynamicRoutes(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s/relations = %d, want 200; body=%s", addr, rec.Code, rec.Body)
		}
		var body map[string][]struct {
			ID string `json:"id"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatalf("decode: %v; body=%s", err, rec.Body)
		}
		var ids []string
		for _, e := range body["cites"] {
			ids = append(ids, e.ID)
		}
		slices.Sort(ids)
		return ids
	}

	if got, want := targetsFor("POL-1@draft"), []string{"FEAT-DRAFT"}; !slices.Equal(got, want) {
		t.Errorf("draft face serves %q, want %q — a faced address must serve its OWN tail", got, want)
	}
	if got, want := targetsFor("POL-1@published"), []string{"FEAT-PUB"}; !slices.Equal(got, want) {
		t.Errorf("published face serves %q, want %q", got, want)
	}
}

// TestFacedAddress_SingleRelationPatchHitsItsOwnTail pins
// [writeHandler.ownedSource]: when a triple carries an edge at TWO tails, a
// PATCH addressed to one face must modify THAT face's edge.
//
// Discovering the tail from the triple instead returns whichever edge the
// store yields first, so `POL-1@draft` could write the published edge's meta
// — the confusion an `@face` address exists to resolve, reintroduced by the
// fix for the bug next to it.
func TestFacedAddress_SingleRelationPatchHitsItsOwnTail(t *testing.T) {
	app, d := facedApp(t, func(st store.Store) *acl.Declarative {
		return mustNewACL(t, &acl.Policy{
			Roles: map[string]acl.RoleDef{"editor": {
				Read:   []string{"*"},
				Create: []string{"*", "policy@draft", "policy@published"},
				Update: []string{"*", "policy@draft", "policy@published"},
				Delete: []string{"*", "policy@draft", "policy@published"},
			}},
			Assignments: map[string]string{"bob": "editor"},
		}, st)
	})
	ctx := context.Background()
	bob := principal.With(ctx, principal.Principal{User: "bob", Tool: principal.ToolDataEntry})

	// ONE triple, TWO tails — the case a tail discovered from the triple
	// cannot distinguish.
	for _, face := range []entity.Face{"published", "draft"} {
		if _, err := app.store.CreateRelation(ctx, entity.RelationKey{From: "POL-1", FromFace: face, Type: "cites", To: "FEAT-1"}, &store.RelationData{
			Properties: map[string]any{"note": string(face) + " original"},
		}); err != nil {
			t.Fatalf("seed %s-tailed edge: %v", face, err)
		}
	}

	// PUBLISHED is addressed deliberately. The store yields a triple's tails
	// in sorted order, so a tail DISCOVERED from the triple is "draft" —
	// addressing the other one is what makes this assertion sensitive to the
	// address being honored rather than to store ordering. (Addressing draft
	// passes either way, which is exactly the accidental-agreement trap that
	// hid BUG-VFHUWO itself.)
	req := httptest.NewRequest(http.MethodPatch,
		"/api/v1/policys/POL-1@published/relations/cites/FEAT-1",
		strings.NewReader(`{"meta":{"note":"published EDITED"}}`))
	req = req.WithContext(gateCtxFor(bob, t, d))
	rec := httptest.NewRecorder()
	app.handleV1DynamicRoutes(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("PATCH = %d, want 200; body=%s", rec.Code, rec.Body)
	}

	noteAt := func(face entity.Face) string {
		t.Helper()
		rel, err := app.store.GetRelation(ctx, entity.RelationKey{From: "POL-1", FromFace: face, Type: "cites", To: "FEAT-1"})
		if err != nil {
			t.Fatalf("read %s-tailed edge: %v", face, err)
		}
		s, _ := rel.Properties["note"].(string)
		return s
	}
	if got, want := noteAt("published"), "published EDITED"; got != want {
		t.Errorf("published edge note = %q, want %q — the addressed tail was not written", got, want)
	}
	if got, want := noteAt("draft"), "draft original"; got != want {
		t.Errorf("draft edge note = %q, want %q — a PATCH to the PUBLISHED face modified it", got, want)
	}
}
