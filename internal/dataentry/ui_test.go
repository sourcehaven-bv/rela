//go:build !headless

package dataentry

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"testing/fstest"

	"github.com/Sourcehaven-BV/rela/internal/httpapi"
	"github.com/Sourcehaven-BV/rela/internal/rootfs"
)

func TestRouterOptions_AddsUI(t *testing.T) {
	if got := len(RouterOptions(httpapi.WithQueryCeiling(1))); got != 2 {
		t.Fatalf("RouterOptions = %d options, want the caller's plus the UI", got)
	}
}

func TestNew_RejectsMissingHost(t *testing.T) {
	cfg := func() *httpapi.Config { return &httpapi.Config{} }
	for _, h := range []httpapi.UIHost{{Config: cfg}, {Files: rootfs.New(t.TempDir())}} {
		if _, err := New(h); err == nil {
			t.Errorf("New(%+v) = nil error, want rejection", h)
		}
	}
}

// TestUI_MountsStaticAndCustom pins the two prefixes Mount registers and that
// /static/ serves the static tree, not the SPA build.
func TestUI_MountsStaticAndCustom(t *testing.T) {
	root := t.TempDir()
	writeCustom(t, root, "logo.svg", "<svg/>")
	cfg := &httpapi.Config{}
	ui, err := newUI(httpapi.UIHost{Files: rootfs.New(root), Config: func() *httpapi.Config { return cfg }},
		fstest.MapFS{"favicon.svg": {Data: []byte("fav")}},
		fstest.MapFS{"index.html": {Data: []byte(testSPAShell)}})
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	ui.Mount(mux)
	for path, want := range map[string]string{
		"/static/favicon.svg": "fav",
		"/_custom/logo.svg":   "<svg/>",
	} {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, http.NoBody))
		if rec.Code != http.StatusOK || rec.Body.String() != want {
			t.Errorf("GET %s = %d %q, want %q", path, rec.Code, rec.Body.String(), want)
		}
	}
}

func TestEmbeddedBuildID_NoBuild(t *testing.T) {
	if CheckEmbeddedSPA() != nil && EmbeddedBuildID() != "" {
		t.Errorf("EmbeddedBuildID = %q without an embedded SPA", EmbeddedBuildID())
	}
}
