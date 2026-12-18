package dataentrywire_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/Sourcehaven-BV/rela/internal/appbuild"
	"github.com/Sourcehaven-BV/rela/internal/httpapi"
)

// withheldProbe reads rela.secrets.token and reports what it saw, so a test
// can tell the operator's secret from the withheld error.
const withheldProbe = `local _, v = pcall(function() return rela.secrets.token end)
`

// writeWithheldDataEntryProject writes a project whose .rela directory holds
// a secret, with one action and one document that each read it.
func writeWithheldDataEntryProject(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	writeFile(t, root, "schema.yaml", `version: "1.0"
entities:
  doc:
    label: Document
    id_prefix: DOC
    id_type: sequential
    properties:
      title:
        type: string
        required: true
`)
	writeFile(t, root, "app.yaml", `app:
  name: Test
actions:
  probe:
    label: Probe
    script: probe.lua
    capabilities: {secrets: [token]}
documents:
  probe:
    title: Probe
    entity_type: doc
    script: probe.lua
    capabilities: {secrets: [token]}
`)
	writeFile(t, root, "actions/probe.lua", withheldProbe+`return {message = "saw: " .. tostring(v)}
`)
	writeFile(t, root, "scripts/probe.lua", withheldProbe+`print("saw: " .. tostring(v))
`)
	writeFile(t, root, ".rela/secrets.yaml", "token: operator-token\n")
	return root
}

// probeBodies runs the action and renders the document, and returns both
// response bodies.
func probeBodies(t *testing.T, app *httpapi.App) (action, document string) {
	t.Helper()
	router := app.NewRouter()

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/_action/probe", strings.NewReader(`{}`))
	req.Header.Set("Content-Type", "application/json")
	router.ServeHTTP(rec, req)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	action = rec.Body.String()

	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/_documents/probe/DOC-001", http.NoBody))
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	return action, rec.Body.String()
}

// Action scripts and document renders run on the App's own Lua deps. Under a
// withheld host config they must see the withheld error, not the secret in
// the shared .rela directory (TKT-3RWQ1PK). Without httpapi.SetLuaHost the
// runtime falls back to that directory and reads the operator's token.
func TestServices_RequestScriptsSeeWithheldHostConfig(t *testing.T) {
	const reason = "withheld by the test host"

	t.Run("withheld", func(t *testing.T) {
		app := newWiredApp(t, writeWithheldDataEntryProject(t), []string{"First"}, appbuild.WithWithheldHostConfig(reason))
		action, document := probeBodies(t, app)
		for name, body := range map[string]string{"action": action, "document": document} {
			require.Contains(t, body, reason, name)
			require.NotContains(t, body, "operator-token", name)
		}
	})

	t.Run("shared", func(t *testing.T) {
		app := newWiredApp(t, writeWithheldDataEntryProject(t), []string{"First"})
		action, document := probeBodies(t, app)
		require.Contains(t, action, "saw: operator-token")
		require.Contains(t, document, "saw: operator-token")
	})
}
