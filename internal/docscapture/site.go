package docscapture

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"strings"

	"github.com/Sourcehaven-BV/rela/pkg/doccapture"
)

// hasChrome reports whether a Chrome/Chromium binary is resolvable, so the
// caller can fail loud (no graceful degradation) before launching.
func hasChrome() (string, bool) {
	for _, name := range chromeNames {
		if p, err := exec.LookPath(name); err == nil {
			return p, true
		}
	}
	for _, p := range chromePaths {
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			return p, true
		}
	}
	return "", false
}

var chromeNames = []string{
	"google-chrome", "google-chrome-stable", "chromium", "chromium-browser", "chrome",
}

var chromePaths = []string{
	"/Applications/Google Chrome.app/Contents/MacOS/Google Chrome",
	"/Applications/Chromium.app/Contents/MacOS/Chromium",
}

// captureURL builds the SPA url for one capture.
//
// `view` selects the screen kind, matching the SPA's own routes, so a manual
// names a view kind rather than a path that would rot with the router. The
// world rides as `?world=`, the parameter a reader's browser carries, so a
// screenshot is the page a reader would see.
func captureURL(base string, s doccapture.Shot) string {
	var path string
	switch s.View {
	case "list":
		path = "/list/" + s.List
	case "entity":
		path = fmt.Sprintf("/entity/%s/%s", s.Type, s.Entity)
	case "search":
		path = "/search"
	case "dashboard":
		path = "/dashboard"
	case "analyze":
		path = "/analyze"
	case "kanban":
		path = "/kanban/" + s.List
	case "calendar":
		path = "/calendar/" + s.List
	case "history":
		path = fmt.Sprintf("/history/%s/%s", s.Type, s.Entity)
	case "create":
		form := s.Form
		if form == "" {
			form = "new_" + s.Type
		}
		path = "/form/" + form
	default:
		form := s.Form
		if form == "" {
			form = "edit_" + s.Type
		}
		path = fmt.Sprintf("/form/%s/%s", form, s.Entity)
	}

	q := url.Values{}
	if s.World != "" {
		q.Set("world", s.World)
	}
	if s.Query != "" {
		q.Set("q", s.Query)
	}
	if len(q) == 0 {
		return base + path
	}
	return base + path + "?" + q.Encode()
}

func trimSlash(s string) string { return strings.TrimRight(s, "/") }

// countVersions reports how many versions the history API lists for a capture's
// entity, through the SAME server and role the screenshot will render as — so
// what the wait observes is exactly what the page will show, rather than a
// privileged or unscoped count that could disagree with the figure.
//
// A non-200 is reported as an error rather than as zero: "history is
// unavailable" and "history is empty" are different answers, and silently
// treating the first as the second would spin until the deadline and then blame
// the sweep for a backend that never had the capability.
func countVersions(ctx context.Context, base string, s doccapture.Shot) (int, error) {
	u := fmt.Sprintf("%s/api/v1/_history/%s/%s",
		trimSlash(base), url.PathEscape(s.Type), url.PathEscape(s.Entity))
	if s.World != "" {
		u += "?world=" + url.QueryEscape(s.World)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, http.NoBody)
	if err != nil {
		return 0, err
	}
	if s.As != "" {
		req.Header.Set(doccapture.RoleHeader, s.As)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return 0, fmt.Errorf("reading version history for %s: %w", s.Entity, err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode == http.StatusNotImplemented {
		return 0, fmt.Errorf(
			"version history is not available on this storage backend, so screenshot{"+
				"view=\"history\", await_versions=...} for %s cannot be satisfied. Version "+
				"history needs the postgres or sqlite backend — build this "+
				"manual with that binary, e.g. `just docs-visual-postgres`", s.Entity)
	}
	if resp.StatusCode != http.StatusOK {
		return 0, fmt.Errorf("reading version history for %s: HTTP %d", s.Entity, resp.StatusCode)
	}
	var body struct {
		Versions []struct{} `json:"versions"`
	}
	if derr := json.NewDecoder(resp.Body).Decode(&body); derr != nil {
		return 0, fmt.Errorf("decoding version history for %s: %w", s.Entity, derr)
	}
	return len(body.Versions), nil
}
