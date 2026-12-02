package dataentry

import (
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
)

func TestHandleAPIPaletteCRUD(t *testing.T) {
	app := newHandlerTestApp(t)

	t.Run("GET returns empty palette when none set", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/_palette", http.NoBody)
		w := httptest.NewRecorder()
		app.appearance.handleAPIPaletteCRUD(w, req)

		if w.Code != http.StatusOK {
			t.Errorf("expected 200, got %d", w.Code)
		}
	})

	t.Run("PUT saves valid palette", func(t *testing.T) {
		body := `{"accent":"#e11d48","badges":{"blue":"#1e40af"}}`
		req := httptest.NewRequest(http.MethodPut, "/api/v1/_palette", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()

		// Need to hold RLock to simulate reloadLockMiddleware
		app.appearance.handleAPISavePalette(w, req)
		if w.Code != http.StatusOK {
			t.Errorf("expected 200, got %d: %s", w.Code, w.Body.String())
		}
		if up := app.palette.UserPalette(); up == nil || up.Accent != "#e11d48" {
			t.Error("palette not saved")
		}
	})

	t.Run("PUT rejects invalid palette", func(t *testing.T) {
		body := `{"accent":"not-hex"}`
		req := httptest.NewRequest(http.MethodPut, "/api/v1/_palette", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		app.appearance.handleAPISavePalette(w, req)
		if w.Code != http.StatusBadRequest {
			t.Errorf("expected 400, got %d", w.Code)
		}
	})

	t.Run("method not allowed", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodDelete, "/api/v1/_palette", http.NoBody)
		w := httptest.NewRecorder()
		app.appearance.handleAPIPaletteCRUD(w, req)

		if w.Code != http.StatusMethodNotAllowed {
			t.Errorf("expected 405, got %d", w.Code)
		}
	})
}

// TestSettings_RelationDefsCarryTargetTypesOnly pins that each relation names
// its target types and lists no targets. The handler holds no store reader,
// so it cannot read an entity (TKT-WJP6PBM).
func TestSettings_RelationDefsCarryTargetTypesOnly(t *testing.T) {
	app := newHandlerTestApp(t)
	rec := httptest.NewRecorder()
	app.appearance.handleAPIGetSettings(rec, httptest.NewRequest(http.MethodGet, "/api/v1/_settings", http.NoBody))
	if strings.Contains(rec.Body.String(), `"targets"`) {
		t.Errorf("settings response lists targets: %s", rec.Body.String())
	}
	var data apiSettingsData
	if err := decodeJSON(rec.Body, &data); err != nil {
		t.Fatalf("decode _settings: %v", err)
	}
	want := map[string][]string{"implements": {"feature"}, "tracked-by": {"epic", "ticket"}}
	for _, rd := range data.AllRelations {
		w, ok := want[rd.Name]
		if !ok {
			continue
		}
		delete(want, rd.Name)
		if !slices.Equal(rd.TargetTypes, w) || rd.TargetType != w[0] {
			t.Errorf("%s: targetType %q, targetTypes %v; want %q, %v", rd.Name, rd.TargetType, rd.TargetTypes, w[0], w)
		}
	}
	if len(want) != 0 {
		t.Errorf("relations missing from settings: %v", want)
	}
}
