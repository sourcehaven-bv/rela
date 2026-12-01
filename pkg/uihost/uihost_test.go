package uihost

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	v1 "github.com/Sourcehaven-BV/rela/pkg/apiwire/v1"
)

func TestLogoTypes(t *testing.T) {
	for _, ext := range []string{"png", "jpeg", "svg", "webp"} {
		ct := LogoContentType(ext)
		if ct == "" || LogoExtForMime(ct) != ext {
			t.Errorf("ext %q: content type %q does not round-trip", ext, ct)
		}
	}
	if LogoContentType("gif") != "" || LogoExtForMime("image/gif") != "" {
		t.Error("gif accepted, want it outside the allowlist")
	}
}

func TestAppEntryContentType(t *testing.T) {
	cases := map[string]string{
		"index.html": "text/html; charset=utf-8",
		"a.MJS":      "text/javascript; charset=utf-8",
		"f.woff2":    "font/woff2",
		"x.unknown":  "application/octet-stream",
		"noext":      "application/octet-stream",
	}
	for entry, want := range cases {
		if got := AppEntryContentType(entry); got != want {
			t.Errorf("AppEntryContentType(%q) = %q, want %q", entry, got, want)
		}
	}
}

func TestWriters(t *testing.T) {
	rec := httptest.NewRecorder()
	WriteJSON(rec, map[string]int{"n": 1})
	if rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != "application/json" || rec.Body.String() != "{\"n\":1}\n" {
		t.Errorf("WriteJSON = %d %q %q", rec.Code, rec.Header().Get("Content-Type"), rec.Body)
	}

	rec = httptest.NewRecorder()
	WriteJSONError(rec, http.StatusBadRequest, "bad")
	if rec.Code != http.StatusBadRequest || rec.Body.String() != "{\"error\":\"bad\"}\n" {
		t.Errorf("WriteJSONError = %d %q", rec.Code, rec.Body)
	}

	rec = httptest.NewRecorder()
	WriteV1Error(rec, httptest.NewRequest(http.MethodGet, "/api/v1/x", http.NoBody), http.StatusNotFound, "not_found", "Not found", "d")
	var e v1.Error
	if err := json.Unmarshal(rec.Body.Bytes(), &e); err != nil {
		t.Fatal(err)
	}
	if rec.Header().Get("Content-Type") != "application/problem+json" ||
		e.Type != "https://rela.dev/errors/not_found" || e.Status != 404 || e.Instance != "/api/v1/x" || e.Detail != "d" {

		t.Errorf("WriteV1Error = %q %+v", rec.Header().Get("Content-Type"), e)
	}
}
