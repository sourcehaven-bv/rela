package httpapi

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func nativeHalyardSecurity(t *testing.T, on bool) *security {
	t.Helper()
	s, err := newSecurity(SecurityConfig{BindAddress: "127.0.0.1:8095", NativeHalyardClients: on})
	if err != nil {
		t.Fatalf("newSecurity: %v", err)
	}
	return s
}

func sameOriginStatus(s *security, method, path string, headers map[string]string) int {
	r := httptest.NewRequest(method, path, http.NoBody)
	for k, v := range headers {
		r.Header.Set(k, v)
	}
	w := httptest.NewRecorder()
	s.requireSameOrigin(okHandler()).ServeHTTP(w, r)
	return w.Code
}

// Without the flag, the Halyard binding refuses a request without Origin, as
// every other browser surface does. This is the production default.
func TestNativeHalyard_RefusedWithoutFlag(t *testing.T) {
	s := nativeHalyardSecurity(t, false)
	for _, path := range []string{"/api/halyard/page/", "/api/halyard/submit", "/api/halyard"} {
		if got := sameOriginStatus(s, http.MethodGet, path, nil); got != http.StatusForbidden {
			t.Errorf("GET %s without flag: got %d, want 403", path, got)
		}
	}
}

// With the flag, a request without any browser signal passes.
func TestNativeHalyard_AllowedWithFlag(t *testing.T) {
	s := nativeHalyardSecurity(t, true)
	for _, path := range []string{"/api/halyard/page/", "/api/halyard/submit", "/api/halyard"} {
		if got := sameOriginStatus(s, http.MethodPost, path, map[string]string{"Authorization": "Bearer x"}); got != http.StatusOK {
			t.Errorf("POST %s with flag: got %d, want 200", path, got)
		}
	}
}

// With the flag, any browser signal keeps the full check: a foreign Origin
// or Referer is refused, and so is a cookie or Sec-Fetch-Site without one.
// Other /api/ paths and look-alike prefixes are not relaxed.
func TestNativeHalyard_BrowserSignalsKeepTheCheck(t *testing.T) {
	s := nativeHalyardSecurity(t, true)
	for name, h := range map[string]map[string]string{
		"foreign origin":  {"Origin": "https://evil.example"},
		"foreign referer": {"Referer": "https://evil.example/x"},
		"null origin":     {"Origin": "null"},
		"cookie":          {"Cookie": "session=1"},
		"sec-fetch-site":  {"Sec-Fetch-Site": "cross-site"},
	} {
		if got := sameOriginStatus(s, http.MethodPost, "/api/halyard/submit", h); got != http.StatusForbidden {
			t.Errorf("%s: got %d, want 403", name, got)
		}
	}
	for _, path := range []string{"/api/command/run", "/api/halyardx/page"} {
		if got := sameOriginStatus(s, http.MethodPost, path, nil); got != http.StatusForbidden {
			t.Errorf("POST %s with flag: got %d, want 403", path, got)
		}
	}
	if got := sameOriginStatus(s, http.MethodPost, "/api/halyard/submit",
		map[string]string{"Origin": "http://localhost:8095"}); got != http.StatusOK {
		t.Errorf("same origin: got %d, want 200", got)
	}
}
