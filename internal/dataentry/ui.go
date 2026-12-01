// Package dataentry is the data-entry web UI: the embedded Vue SPA, its
// shell, the operator's custom/ CSS and JS, and the <rela-editor> bundle for
// custom apps. It plugs into [httpapi.App.NewRouter] through [RouterOptions]; httpapi
// never imports it, so an API-only server builds without it.
package dataentry

import (
	"fmt"
	"io/fs"
	"log/slog"
	"net/http"
	"strconv"
	"strings"

	v1 "github.com/Sourcehaven-BV/rela/internal/apiwire/v1"
	"github.com/Sourcehaven-BV/rela/internal/dataentry/uiconfig"
	"github.com/Sourcehaven-BV/rela/internal/httpapi"
)

// option is the router option that serves the web UI. A headless build has
// no UI, so it returns nil.
func option() httpapi.RouterOption {
	if httpapi.Headless {
		return nil
	}
	return httpapi.WithUI(func(h httpapi.UIHost) httpapi.UI {
		ui, err := New(h)
		// coverage-ignore-start: panic-invariant: NewRouter always passes Files and Config
		if err != nil {
			panic(err)
		}
		// coverage-ignore-end
		return ui
	})
}

// RouterOptions appends the option that serves the web UI to opts, so it
// replaces any WithUI the caller passed. A headless build has no UI and
// returns opts unchanged.
func RouterOptions(opts ...httpapi.RouterOption) []httpapi.RouterOption {
	if o := option(); o != nil {
		opts = append(opts, o)
	}
	return opts
}

// UI serves the embedded SPA for one [httpapi.App]. It implements
// [httpapi.UI].
type UI struct {
	static     http.Handler
	custom     *customAssets
	root       http.Handler
	appearance *appearanceAPI
	config     configRoute
	routes     []httpapi.APIRoute
}

// New builds the UI over the embedded build. Nil: h.Files, h.State,
// h.Config and every func in h.Look and h.Edit are rejected, because a missing one would
// fail on the first request; h.Routes may be empty.
func New(h httpapi.UIHost) (*UI, error) {
	staticFS, err := fs.Sub(staticFiles, "static")
	// coverage-ignore-start: defensive: fs.Sub on the compile-time embed.FS with a literal path cannot fail
	if err != nil {
		return nil, fmt.Errorf("mount embedded static filesystem (static): %w", err)
	}
	spaFS, err := fs.Sub(staticFiles, "static/v2")
	if err != nil {
		return nil, fmt.Errorf("mount embedded SPA filesystem (static/v2): %w", err)
	}
	// coverage-ignore-end
	return newUI(h, staticFS, spaFS)
}

func newUI(h httpapi.UIHost, staticFS, spaFS fs.FS) (*UI, error) {
	if err := checkHost(h); err != nil {
		return nil, err
	}
	shell, shellErr := fs.ReadFile(spaFS, spaIndexFile)
	custom := newCustomAssets(h.Files, shell, func() bool {
		return shellErr == nil && !h.State().Cfg.App.DisableCustomInjection
	})
	return &UI{
		static: http.StripPrefix("/static/", http.FileServer(http.FS(staticFS))),
		custom: custom,
		root: spaHandlerWithCustom(spaFS, custom, func() ShellBoot {
			cfg := h.State().Cfg
			return shellBootOf(cfg.App, cfg.Account)
		}),
		appearance: &appearanceAPI{state: h.State, look: h.Look, edit: h.Edit},
		config:     configRoute{state: h.State, apiCfg: h.Config},
		routes:     h.Routes,
	}, nil
}

// Mount registers /static/ and /_custom/ on the router's outer mux.
func (u *UI) Mount(mux *http.ServeMux) {
	mux.Handle("/static/", u.static)
	mux.HandleFunc(customURLPrefix, u.custom.serveAsset)
}

// MountAPI registers the API routes only the SPA calls on the router's
// `/api/` mux. See [httpapi.UI.MountAPI].
func (u *UI) MountAPI(mux *http.ServeMux) {
	mux.HandleFunc("/api/v1/_config", u.config.serve)
	mux.HandleFunc("/api/v1/_settings", u.appearance.handleAPISettingsCRUD)
	mux.HandleFunc("/api/v1/_palette", u.appearance.handleAPIPaletteCRUD)
	mux.HandleFunc("/api/v1/_theme/logo", u.appearance.handleAPIThemeLogo)
	mux.HandleFunc("/api/v1/_theme/export", u.appearance.handleAPIThemeExport)
	mux.HandleFunc("/api/v1/_theme/import", u.appearance.handleAPIThemeImport)
	for _, r := range u.routes {
		mux.Handle(r.Pattern, r.Handler)
	}
}

// Root is the SPA catch-all: the shell for a client route, a file otherwise.
func (u *UI) Root() http.Handler { return u.root }

// EditorBundle returns the embedded <rela-editor> script and stylesheet, nil
// when the build has none.
func (u *UI) EditorBundle() (js, css []byte) {
	return editorAsset("rela-editor.js"), editorAsset("rela-editor.css")
}

// checkHost reports the first field of h that [New] requires and h lacks.
func checkHost(h httpapi.UIHost) error {
	l, e := h.Look, h.Edit
	for _, f := range []struct {
		name    string
		missing bool
	}{
		{"Files", h.Files == nil}, {"State", h.State == nil}, {"Config", h.Config == nil},
		{"Look.Logo", l.Logo == nil}, {"Look.LogoURL", l.LogoURL == nil},
		{"Look.UserPalette", l.UserPalette == nil}, {"Look.UserDefaults", l.UserDefaults == nil},
		{"Edit.PermitsEdit", e.PermitsEdit == nil}, {"Edit.SaveLogo", e.SaveLogo == nil},
		{"Edit.DeleteLogo", e.DeleteLogo == nil}, {"Edit.SavePalette", e.SavePalette == nil},
		{"Edit.SaveDefaults", e.SaveDefaults == nil},
	} {
		if f.missing {
			return fmt.Errorf("dataentry.New: UIHost.%s is required", f.name)
		}
	}
	return nil
}

func editorAsset(name string) []byte {
	b, err := fs.ReadFile(appEditorDist, "app_editor_dist/"+name)
	if err != nil {
		return nil
	}
	return b
}

// CheckEmbeddedSPA verifies that the embedded Vue SPA bundle is present and
// usable. Production entry points (cmd/rela-server, cmd/rela-desktop) call it
// at startup so a missing or empty build fails loudly instead of silently
// serving a directory listing (the BUG-W144 regression class).
//
// It fails in a headless build too, which embeds no SPA by design: a caller
// that serves the UI must not run headless. rela-server skips the check there.
func CheckEmbeddedSPA() error {
	spaFS, err := fs.Sub(staticFiles, "static/v2")
	// coverage-ignore-start: defensive: fs.Sub on the compile-time embed.FS with the literal "static/v2" path cannot
	// fail
	if err != nil {
		return fmt.Errorf("mount embedded SPA filesystem (static/v2): %w", err)
	}
	if _, err := fs.Stat(spaFS, spaIndexFile); err != nil {
		// coverage-ignore-end
		return fmt.Errorf("embedded SPA is missing index.html (run `just build-frontend`): %w", err)
	}
	return nil
}

// EmbeddedBuildID returns the build id the SPA build wrote next to its
// bundle, or "" when the bundle has none (a development tree).
func EmbeddedBuildID() string {
	b, err := fs.ReadFile(staticFiles, "static/v2/build-id.txt")
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}

// spaHandlerWithCustom wraps spaHandler so a request resolving to the SPA
// shell gets a variant referencing the operator's custom.css/custom.js. An
// unreadable shell degrades to the plain SPA handler; real files pass through.
//
// The four shells are precomputed, and which one to serve is chosen per
// request by an existence check, so adding custom.css needs no restart. boot
// names the app and its language and is rewritten per request, because
// data-entry.yaml is reloadable.
func spaHandlerWithCustom(fsys fs.FS, custom *customAssets, boot func() ShellBoot) http.Handler {
	return http.HandlerFunc(spaShell{fsys: fsys, custom: custom, boot: boot, fallback: spaHandler(fsys)}.handleShell)
}

// spaShell serves the SPA for [spaHandlerWithCustom]. A named handler, so a
// trace of a request to the SPA names it.
type spaShell struct {
	fsys     fs.FS
	custom   *customAssets
	boot     func() ShellBoot
	fallback http.Handler
}

//archplan:auth=none reason="the SPA shell and its static files load before login"
func (s spaShell) handleShell(w http.ResponseWriter, r *http.Request) {
	body := s.custom.shell(r.Context())
	if body == nil || !servesSPAShell(s.fsys, r.URL.Path) {
		s.fallback.ServeHTTP(w, r)
		return
	}
	body = bootShell(body, s.boot())

	h := w.Header()
	h.Set("Content-Type", "text/html; charset=utf-8")
	h.Set("Content-Length", strconv.Itoa(len(body)))
	if r.Method == http.MethodHead {
		return
	}
	_, _ = w.Write(body)
}

// servesSPAShell reports whether a request path falls through to the SPA shell
// rather than resolving to a real embedded file. Mirrors spaHandler's rule.
func servesSPAShell(fsys fs.FS, urlPath string) bool {
	if urlPath == "" || urlPath == "/" {
		return true
	}
	_, err := fs.Stat(fsys, strings.TrimPrefix(urlPath, "/"))
	return err != nil
}

// spaHandler wraps a filesystem and serves index.html for any path that doesn't
// match an existing file. This enables client-side routing in SPAs.
func spaHandler(fsys fs.FS) http.Handler {
	fileServer := http.FileServer(http.FS(fsys))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path := r.URL.Path
		if path == "" || path == "/" {
			path = "index.html"
		}

		if _, err := fs.Stat(fsys, strings.TrimPrefix(path, "/")); err != nil {
			r.URL.Path = "/"
		}

		fileServer.ServeHTTP(w, r)
	})
}

// configRoute serves `/api/v1/_config`, the SPA's boot configuration. It is
// a UI route: only the SPA calls it, and a headless build answers 404. The
// API part comes from httpapi; the keys the UI owns come from uiconfig.
type configRoute struct {
	state  func() *httpapi.Schema
	apiCfg func(r *http.Request, s *httpapi.Schema) v1.Config
}

//archplan:auth=required reason="navigation config, served verbatim"
func (c configRoute) serve(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		httpapi.WriteV1Error(w, r, http.StatusMethodNotAllowed, "method_not_allowed", "Method not allowed", "")
		return
	}
	s := c.state()
	ui, err := uiconfig.Of(s.Cfg)
	if err != nil {
		slog.Error("dataentry: reading the UI configuration", "err", err)
		httpapi.WriteV1Error(w, r, http.StatusInternalServerError, "internal_error", "Internal server error", "")
		return
	}
	out := c.apiCfg(r, s)
	out.App.About = aboutWire(ui.About)
	if q := ui.QuickEntry; q != nil {
		out.App.QuickEntry = &v1.QuickEntry{Form: q.Form, List: q.List, Shortcut: q.Shortcut}
	}
	w.Header().Set("Cache-Control", "no-cache, no-store, must-revalidate")
	httpapi.WriteJSON(w, out)
}

// aboutWire projects `app.about:` and leaves out a link that fails the
// load-time rule ([uiconfig.AboutConfig.ServedLinks]).
func aboutWire(a uiconfig.AboutConfig) *v1.AppAbout {
	out := v1.AppAbout{Version: a.Version}
	for _, l := range a.ServedLinks() {
		out.Links = append(out.Links, v1.AppAboutLink{Label: l.Label, URL: l.URL})
	}
	if out.Version == "" && len(out.Links) == 0 {
		return nil
	}
	return &out
}
