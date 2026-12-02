package relaserver

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

// TestShellOrHeadless pins the tenant-free fallback: without a UI shell, `/`
// answers the headless pointer to the API and other paths 404.
func TestShellOrHeadless(t *testing.T) {
	ui := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("shell")) })
	rec := httptest.NewRecorder()
	shellOrHeadless(ui).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", http.NoBody))
	if rec.Body.String() != "shell" {
		t.Errorf("with a shell: GET / = %q, want the shell", rec.Body.String())
	}
	for path, want := range map[string]int{"/": http.StatusOK, "/static/favicon.svg": http.StatusNotFound} {
		rec := httptest.NewRecorder()
		shellOrHeadless(nil).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, http.NoBody))
		if rec.Code != want {
			t.Errorf("headless: GET %s = %d, want %d", path, rec.Code, want)
		}
	}
}
