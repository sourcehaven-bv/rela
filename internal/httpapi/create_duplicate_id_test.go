package httpapi

import (
	"net/http"
	"strings"
	"testing"
)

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

	stored := decodeEntityResponse(t, doRequest(t, app, http.MethodGet, "/api/v1/tags/TAG-dup"))
	if got := stored.Properties["name"]; got != "Existing" {
		t.Errorf("name after the refused duplicate = %v, want Existing", got)
	}
}
