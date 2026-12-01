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
	full := func() httpapi.UIHost { return testHost(t, rootfs.New(t.TempDir()), &httpapi.Config{}) }
	cases := []struct {
		name string
		drop func(h *httpapi.UIHost)
	}{
		{"files", func(h *httpapi.UIHost) { h.Files = nil }},
		{"state", func(h *httpapi.UIHost) { h.State = nil }},
		{"config", func(h *httpapi.UIHost) { h.Config = nil }},
		{"logo", func(h *httpapi.UIHost) { h.Look.Logo = nil }},
		{"logo url", func(h *httpapi.UIHost) { h.Look.LogoURL = nil }},
		{"user palette", func(h *httpapi.UIHost) { h.Look.UserPalette = nil }},
		{"user defaults", func(h *httpapi.UIHost) { h.Look.UserDefaults = nil }},
		{"permits edit", func(h *httpapi.UIHost) { h.Edit.PermitsEdit = nil }},
		{"save logo", func(h *httpapi.UIHost) { h.Edit.SaveLogo = nil }},
		{"delete logo", func(h *httpapi.UIHost) { h.Edit.DeleteLogo = nil }},
		{"save palette", func(h *httpapi.UIHost) { h.Edit.SavePalette = nil }},
		{"save defaults", func(h *httpapi.UIHost) { h.Edit.SaveDefaults = nil }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h := full()
			tc.drop(&h)
			if _, err := New(h); err == nil {
				t.Errorf("New without %s = nil error, want rejection", tc.name)
			}
		})
	}
}

// TestUI_MountsStaticAndCustom pins the two prefixes Mount registers and that
// /static/ serves the static tree, not the SPA build.
func TestUI_MountsStaticAndCustom(t *testing.T) {
	root := t.TempDir()
	writeCustom(t, root, "logo.svg", "<svg/>")
	cfg := &httpapi.Config{}
	ui, err := newUI(testHost(t, rootfs.New(root), cfg),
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
