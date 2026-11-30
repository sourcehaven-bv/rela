package httpapi

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestIsCSRFExempt_ScriptClientSegments(t *testing.T) {
	cases := []struct {
		name    string
		method  string
		path    string
		headers map[string]string
		want    bool
	}{
		{"events", http.MethodGet, "/api/v1/_events", nil, true},
		{"live subscriptions", http.MethodGet, "/api/v1/_events/c1/subscriptions", nil, true},
		{"me", http.MethodGet, "/api/v1/_me", nil, true},
		{"action", http.MethodGet, "/api/v1/_action/approve", nil, true},
		{"actions sibling not covered", http.MethodGet, "/api/v1/_actionsx", nil, false},
		{"inbox", http.MethodGet, "/api/v1/_inbox", nil, true},
		{"inbox summary", http.MethodGet, "/api/v1/_inbox/summary", nil, true},
		{"prefix sibling not covered", http.MethodGet, "/api/v1/_mentions", nil, false},
		{"me prefix sibling not covered", http.MethodGet, "/api/v1/_meta", nil, false},
		{"cookie keeps the check", http.MethodGet, "/api/v1/_events", map[string]string{"Cookie": "s=1"}, false},
		{"origin keeps the check", http.MethodGet, "/api/v1/_me", map[string]string{"Origin": "https://evil.example"}, false},
		{"action post", http.MethodPost, "/api/v1/_action/approve", nil, true},
		{"live put", http.MethodPut, "/api/v1/_events/c1/subscriptions", nil, true},
		{"me post", http.MethodPost, "/api/v1/_me", nil, true},
		{"cookie action post keeps the check", http.MethodPost, "/api/v1/_action/approve",
			map[string]string{"Cookie": "s=1"}, false},
		{"cross-site live put keeps the check", http.MethodPut, "/api/v1/_events/c1/subscriptions",
			map[string]string{"Origin": "https://evil.example", "Sec-Fetch-Site": "cross-site"}, false},
		{"sec-fetch keeps the check", http.MethodGet, "/api/v1/_inbox", map[string]string{"Sec-Fetch-Site": "cross-site"}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := httptest.NewRequest(tc.method, tc.path, http.NoBody)
			for k, v := range tc.headers {
				r.Header.Set(k, v)
			}
			if got := isCSRFExempt(r); got != tc.want {
				t.Errorf("isCSRFExempt(%s) = %v, want %v", tc.path, got, tc.want)
			}
		})
	}
}
