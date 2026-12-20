package httpapi_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/Sourcehaven-BV/rela/internal/cmdexec"
	"github.com/Sourcehaven-BV/rela/internal/dataentryconfig"
)

func visibilityRequest(t *testing.T, g *goldenApp, user, path string) *httptest.ResponseRecorder {
	t.Helper()
	req := goldenRequest(t, goldenCase{
		variant: goldenDeclHeader, as: user,
		goldenEndpoint: goldenEndpoint{method: http.MethodGet, path: path},
	})
	rec := httptest.NewRecorder()
	serveFailingOnPanic(t, g.router, rec, req)
	return rec
}

func TestStructuredSearchFieldVisibility(t *testing.T) {
	g := newGoldenApp(t, goldenDeclHeader)
	for _, q := range []string{
		"type:ticket prop:secret=bravo-secret", "type:ticket sort:secret",
		"Bravo prop:secret=bravo-secret", "Bravo sort:title sort:secret", "sort:secret",
	} {
		scope, err := json.Marshal(map[string]string{"source": "search", "q": q})
		require.NoError(t, err)
		for _, path := range []string{
			"/api/v1/_search?q=" + url.QueryEscape(q),
			"/api/v1/_position?id=TKT-2&scope=" + url.QueryEscape(string(scope)),
		} {
			t.Run(path, func(t *testing.T) {
				rec := visibilityRequest(t, g, goldenViewer, path)
				require.Equal(t, 400, rec.Code, rec.Body.String())
				require.Contains(t, rec.Body.String(), "property_not_visible")
			})
		}
	}
	rec := visibilityRequest(t, g, goldenAdmin, "/api/v1/_search?q=type:ticket+prop:secret=bravo-secret")
	require.Equal(t, 200, rec.Code, rec.Body.String())
	require.Contains(t, rec.Body.String(), "TKT-2")
}

func TestCommandDocumentFieldVisibility(t *testing.T) {
	runner, err := cmdexec.New(10*time.Second, 1024)
	require.NoError(t, err)
	if _, _, err = runner.Run(t.Context(), []string{"true"}, nil, true); err != nil {
		t.Skip(err)
	}
	g := newGoldenApp(t, goldenDeclHeader)
	g.app.State().Cfg.Documents["visible_entry"] = dataentryconfig.DocumentConfig{
		EntityType: "ticket", Command: []string{"cat", "{in}"},
	}
	for i, user := range []string{goldenAdmin, goldenViewer, goldenViewer, goldenAdmin} {
		rec := visibilityRequest(t, g, user, "/api/v1/_documents/visible_entry/TKT-2?format=markdown")
		require.Equal(t, 200, rec.Code, rec.Body.String())
		var result struct{ Cached bool }
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &result))
		require.Equal(t, i >= 2, result.Cached)
		require.Contains(t, rec.Body.String(), "TKT-2")
		if user == goldenViewer {
			require.NotContains(t, rec.Body.String(), "bravo-secret")
		} else {
			require.Contains(t, rec.Body.String(), "bravo-secret")
		}
	}
}
