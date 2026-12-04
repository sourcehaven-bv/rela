package httpapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/Sourcehaven-BV/rela/internal/dataentryconfig"
	"github.com/Sourcehaven-BV/rela/internal/entity"
	v1 "github.com/Sourcehaven-BV/rela/pkg/apiwire/v1"
)

// TestDocuments_FormatMarkdown pins `format=markdown`: both document kinds
// answer the composed Markdown instead of HTML, and any other format is a
// 400 before anything renders.
func TestDocuments_FormatMarkdown(t *testing.T) {
	app := newTestAppV1(t)
	tkt := &entity.Entity{ID: "TKT-001", Type: "ticket", Properties: map[string]any{"title": "a ticket"}}
	seedEntity(app, tkt)
	fake := withFakeDocRenderer(t, app, tkt)
	app.State().Cfg.Documents = map[string]dataentryconfig.DocumentConfig{
		"review":  {Script: "docs/review.lua"},
		"summary": {EntityType: "ticket", Script: "docs/summary.lua"},
	}
	get := func(path string) (*httptest.ResponseRecorder, v1.DocumentResponse) {
		rec := httptest.NewRecorder()
		app.handleV1Documents(rec, httptest.NewRequest(http.MethodGet, path, http.NoBody).WithContext(t.Context()))
		var resp v1.DocumentResponse
		if rec.Code == http.StatusOK {
			require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &resp))
		}
		return rec, resp
	}
	for _, path := range []string{"/api/v1/_documents/review", "/api/v1/_documents/summary/TKT-001"} {
		t.Run(path, func(t *testing.T) {
			rec, resp := get(path + "?format=markdown")
			require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
			require.Equal(t, "# Rendered", resp.Markdown)
			require.Empty(t, resp.HTML)

			rec, resp = get(path)
			require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
			require.Contains(t, resp.HTML, "Rendered")
			require.Empty(t, resp.Markdown)

			before := fake.callCount()
			rec, _ = get(path + "?format=pdf")
			require.Equal(t, http.StatusBadRequest, rec.Code)
			require.Equal(t, before, fake.callCount(), "a refused format renders nothing")
		})
	}
}

// A cached Markdown file is served only with the HTML it was rendered with,
// so concurrent renders cannot pair one render's HTML with another's
// Markdown.
func TestDocuments_CachedMarkdownPairsWithItsHTML(t *testing.T) {
	file := pairMarkdown("# One", "<h1>One</h1>")
	require.Equal(t, "# One", pairedMarkdown(file, []byte("<h1>One</h1>")))
	require.Empty(t, pairedMarkdown(file, []byte("<h1>Two</h1>")), "HTML from another render")
	require.Empty(t, pairedMarkdown([]byte("# One"), []byte("<h1>One</h1>")), "a file without a hash")
	require.Empty(t, pairedMarkdown(nil, []byte("<h1>One</h1>")), "no file")
	require.Equal(t, "a\nb", pairedMarkdown(pairMarkdown("a\nb", "x"), []byte("x")), "Markdown with newlines")
}
