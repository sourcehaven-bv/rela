package httpapi

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// routeJSON drives a JSON request through the production router.
func routeJSON(t *testing.T, app *App, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	uiRouter(app).ServeHTTP(rec, req)
	return rec
}

// TestV1CreateEntity_ManualIDTakenIsRefused pins that a manual-ID create
// reusing an existing ID is refused, and that the problem names the ID so
// the form can show it (e2e forms-id-controls "surfaces duplicate-ID server
// error message").
func TestV1CreateEntity_ManualIDTakenIsRefused(t *testing.T) {
	app := newManualPrefixedTestApp(t)

	first := routeJSON(t, app, http.MethodPost, "/api/v1/tags", `{"id":"TAG-dup","properties":{"name":"Existing"}}`)
	if first.Code != http.StatusCreated {
		t.Fatalf("first create: status = %d, body = %s", first.Code, first.Body.String())
	}

	second := routeJSON(t, app, http.MethodPost, "/api/v1/tags",
		`{"id":"TAG-dup","properties":{"name":"Duplicate attempt"}}`)
	if second.Code != http.StatusUnprocessableEntity {
		t.Fatalf("duplicate create: status = %d, want 422; body = %s", second.Code, second.Body.String())
	}
	body := second.Body.String()
	for _, want := range []string{"already exists", "TAG-dup"} {
		if !strings.Contains(body, want) {
			t.Errorf("problem body does not contain %q: %s", want, body)
		}
	}

	get := doRequest(t, app, http.MethodGet, "/api/v1/tags/TAG-dup")
	if get.Code != http.StatusOK {
		t.Fatalf("GET after refused duplicate: status = %d, body = %s", get.Code, get.Body.String())
	}
	if !strings.Contains(get.Body.String(), "Existing") || strings.Contains(get.Body.String(), "Duplicate attempt") {
		t.Errorf("the refused create changed the stored entity: %s", get.Body.String())
	}
}
