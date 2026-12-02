package httpapi_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// TestUIRoutes_FullBuildServesThemOnTheAPIMux pins that a full build serves
// every API route only the UI calls, and that each passes the API mux's
// middleware: a mount on the outer mux would lose the no-store header
// (TKT-9A12WUZ).
func TestUIRoutes_FullBuildServesThemOnTheAPIMux(t *testing.T) {
	g := newGoldenApp(t, goldenNopVariant)
	for _, p := range []string{
		"/api/v1/_settings", "/api/v1/_palette", "/api/v1/_theme/logo", "/api/v1/_theme/export",
		"/api/v1/_theme/import", "/api/v1/_sidebar", "/api/v1/_sidepanel/ticket_form/TKT-1",
		"/api/v1/_nav_status", "/api/v1/_nav_items", "/api/v1/_page_status", "/api/v1/_dashboard",
		"/api/v1/_dashboard/card",
	} {
		t.Run(p, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, p, http.NoBody)
			req.Host = goldenHost
			req.Header.Set("Origin", "http://"+goldenHost)
			rec := httptest.NewRecorder()
			g.router.ServeHTTP(rec, req)
			if rec.Code == http.StatusNotFound && strings.TrimSpace(rec.Body.String()) == "404 page not found" {
				t.Fatalf("GET %s is not registered", p)
			}
			if cc := rec.Header().Get("Cache-Control"); !strings.Contains(cc, "no-store") {
				t.Errorf("GET %s Cache-Control = %q, want no-store", p, cc)
			}
		})
	}
}
