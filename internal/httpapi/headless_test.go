//go:build headless

package httpapi

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

// TestHeadless_Router pins what a headless build serves: the API as usual,
// a text pointer at `/`, and 404 for every UI path.
func TestHeadless_Router(t *testing.T) {
	if !Headless {
		t.Fatal("Headless = false under the headless build tag")
	}
	router := newTestAppV1(t).NewRouter()
	for _, tc := range []struct {
		method, path string
		code         int
	}{
		{http.MethodGet, "/api/v1/_schema", http.StatusOK},
		{http.MethodGet, "/api/v1/_openapi.json", http.StatusOK},
		{http.MethodGet, "/", http.StatusOK},
		{http.MethodHead, "/", http.StatusOK},
		{http.MethodGet, "/index.html", http.StatusNotFound},
		{http.MethodGet, "/assets/index-abc.js", http.StatusNotFound},
		{http.MethodGet, "/static/favicon.svg", http.StatusNotFound},
		{http.MethodGet, "/tickets/TKT-1", http.StatusNotFound},
		{http.MethodGet, "/_custom/custom.css", http.StatusNotFound},
	} {
		t.Run(tc.method+" "+tc.path, func(t *testing.T) {
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, httptest.NewRequest(tc.method, tc.path, http.NoBody))
			if rec.Code != tc.code {
				t.Fatalf("status = %d, want %d; body %q", rec.Code, tc.code, rec.Body.String())
			}
		})
	}
}
