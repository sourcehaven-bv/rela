package dataentry

import (
	"log/slog"
	"net/http"

	v1 "github.com/Sourcehaven-BV/rela/internal/apiwire/v1"
	"github.com/Sourcehaven-BV/rela/internal/dataentry/uiconfig"
	"github.com/Sourcehaven-BV/rela/internal/httpapi"
)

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
