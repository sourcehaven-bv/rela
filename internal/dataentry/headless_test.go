//go:build headless

package dataentry

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

// TestHeadless_NoEmbeddedUI pins that a headless build compiles in no UI
// bytes, and that the startup check and the tenant-free shell agree.
func TestHeadless_NoEmbeddedUI(t *testing.T) {
	if err := CheckEmbeddedSPA(); err == nil {
		t.Error("CheckEmbeddedSPA() = nil, want an error: a headless build embeds no SPA")
	}
	if id := EmbeddedBuildID(); id != "" {
		t.Errorf("EmbeddedBuildID() = %q, want empty", id)
	}
	if b, _ := (&UI{}).EditorBundle(); b != nil {
		t.Errorf("editor bundle embedded (%d bytes), want none", len(b))
	}
	for path, want := range map[string]int{
		"/":                    http.StatusOK,
		"/static/favicon.svg":  http.StatusNotFound,
		"/assets/index-abc.js": http.StatusNotFound,
	} {
		rec := httptest.NewRecorder()
		StaticShell(ShellBoot{}).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, http.NoBody))
		if rec.Code != want {
			t.Errorf("StaticShell %s = %d, want %d", path, rec.Code, want)
		}
	}
}

func TestHeadless_RouterOptionsAddsNoUI(t *testing.T) {
	if got := len(RouterOptions()); got != 0 {
		t.Fatalf("RouterOptions() = %d options in a headless build, want 0", got)
	}
}
