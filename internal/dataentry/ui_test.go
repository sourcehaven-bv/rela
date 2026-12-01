//go:build !headless

package dataentry

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"testing/fstest"

	"github.com/Sourcehaven-BV/rela/pkg/uihost"
	"github.com/Sourcehaven-BV/rela/pkg/uihost/uiconf"
)

func TestBuilder_ServesUI(t *testing.T) {
	if Builder() == nil {
		t.Fatal("Builder() = nil, want the UI in a build with one")
	}
}

func TestNew_RejectsMissingHost(t *testing.T) {
	full := func() uihost.Host { return testHost(t, customFS(t.TempDir()), &uiconf.Config{}) }
	cases := []struct {
		name string
		drop func(h *uihost.Host)
	}{
		{"files", func(h *uihost.Host) { h.Files = nil }},
		{"state", func(h *uihost.Host) { h.State = nil }},
		{"internal error", func(h *uihost.Host) { h.InternalError = nil }},
		{"logo", func(h *uihost.Host) { h.Look.Logo = nil }},
		{"logo url", func(h *uihost.Host) { h.Look.LogoURL = nil }},
		{"user palette", func(h *uihost.Host) { h.Look.UserPalette = nil }},
		{"user defaults", func(h *uihost.Host) { h.Look.UserDefaults = nil }},
		{"permits edit", func(h *uihost.Host) { h.Edit.PermitsEdit = nil }},
		{"save logo", func(h *uihost.Host) { h.Edit.SaveLogo = nil }},
		{"delete logo", func(h *uihost.Host) { h.Edit.DeleteLogo = nil }},
		{"save palette", func(h *uihost.Host) { h.Edit.SavePalette = nil }},
		{"save defaults", func(h *uihost.Host) { h.Edit.SaveDefaults = nil }},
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
	cfg := &uiconf.Config{}
	ui, err := newUI(testHost(t, customFS(root), cfg),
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
