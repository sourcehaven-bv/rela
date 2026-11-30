package dataentry

import (
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/Sourcehaven-BV/rela/internal/httpapi"
	"github.com/Sourcehaven-BV/rela/internal/rootfs"
)

const testSPAShell = "<!doctype html><html lang=\"en\"><head><title>rela</title></head><body></body></html>"

// testRouter serves a UI over a stub SPA build and the project at root the
// way NewRouter mounts it: Mount on the outer mux, Root at `/`.
func testRouter(t *testing.T, root string, cfg *httpapi.Config) http.Handler {
	t.Helper()
	spa := fstest.MapFS{
		"index.html":  {Data: []byte(testSPAShell)},
		"favicon.svg": {Data: []byte("<svg/>")},
	}
	ui, err := newUI(httpapi.UIHost{Files: rootfs.New(root), Config: func() *httpapi.Config { return cfg }},
		fstest.MapFS{}, spa)
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	ui.Mount(mux)
	mux.Handle("/", ui.Root())
	return mux
}

// TestSPAShellInjection exercises the mounted UI: a stock deployment's shell
// must be byte-identical to the built one after the boot rewrite, and an injected shell must carry
// a correct Content-Length (http.FileServer's headers describe the ORIGINAL
// bytes, which we no longer serve).
func TestSPAShellInjection(t *testing.T) {
	tests := []struct {
		name     string
		files    []string
		wantCSS  bool
		wantJS   bool
		disabled bool
	}{
		{name: "stock deployment is byte-identical"},
		{name: "css only", files: []string{customCSSFile}, wantCSS: true},
		{name: "js only", files: []string{customJSFile}, wantJS: true},
		{name: "both", files: []string{customCSSFile, customJSFile}, wantCSS: true, wantJS: true},
		{name: "disabled serves stock shell", files: []string{customCSSFile, customJSFile}, disabled: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			root := t.TempDir()
			for _, f := range tt.files {
				writeCustom(t, root, f, "/* x */")
			}
			cfg := &httpapi.Config{}
			cfg.App.Name = "Tracker"
			cfg.App.DisableCustomInjection = tt.disabled

			rec := httptest.NewRecorder()
			testRouter(t, root, cfg).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", http.NoBody))

			if rec.Code != http.StatusOK {
				t.Fatalf("status = %d, want 200", rec.Code)
			}
			body := rec.Body.String()

			if gotCSS := strings.Contains(body, customCSSTag); gotCSS != tt.wantCSS {
				t.Errorf("css tag present = %v, want %v", gotCSS, tt.wantCSS)
			}
			if gotJS := strings.Contains(body, customJSTag); gotJS != tt.wantJS {
				t.Errorf("js tag present = %v, want %v", gotJS, tt.wantJS)
			}

			// The strongest form of "no injection". The router still applies
			// the boot rewrite (title, lang, metas), so compare against that.
			stock := bootShell([]byte(testSPAShell), shellBootOf(cfg.App, cfg.Account))
			if !tt.wantCSS && !tt.wantJS && body != string(stock) {
				t.Errorf("shell differs from the embedded original with no injection expected")
			}

			// Content-Length must describe what we actually wrote.
			if cl := rec.Header().Get("Content-Length"); cl != "" {
				if cl != strconv.Itoa(len(body)) {
					t.Errorf("Content-Length = %s, want %d", cl, len(body))
				}
			}
		})
	}
}

// TestSPAShellInjection_ClientRouteAlsoInjected pins that a deep client-side
// route (which falls through to the shell) gets the same treatment as "/".
// Without this, a customisation would apply on the dashboard but vanish on a
// hard refresh of any other route.
func TestSPAShellInjection_ClientRouteAlsoInjected(t *testing.T) {
	root := t.TempDir()
	writeCustom(t, root, customCSSFile, "/* x */")

	rec := httptest.NewRecorder()
	testRouter(t, root, &httpapi.Config{}).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/list/tickets", http.NoBody))

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), customCSSTag) {
		t.Error("client-side route did not receive the injected stylesheet")
	}
}

// TestSPAAssetsNotInjected pins that real embedded assets are delegated
// untouched — only the shell is rewritten.
func TestSPAAssetsNotInjected(t *testing.T) {
	root := t.TempDir()
	writeCustom(t, root, customCSSFile, "/* x */")

	rec := httptest.NewRecorder()
	testRouter(t, root, &httpapi.Config{}).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/favicon.svg", http.NoBody))

	if strings.Contains(rec.Body.String(), customCSSTag) {
		t.Error("a real asset response was rewritten; only the SPA shell may be injected")
	}
}
