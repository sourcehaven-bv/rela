package halyardui

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
)

func TestWebRoot(t *testing.T) {
	built := fstest.MapFS{
		"index.html":        {Data: []byte("<!doctype html><div id=app></div>")},
		"assets/app-1.js":   {Data: []byte("console.log(1)")},
		"assets/sub/x.css":  {Data: []byte("a{}")},
		".gitkeep":          {Data: nil},
		"assets/sub/.empty": {Data: nil},
	}
	tests := []struct {
		name  string
		dist  fstest.MapFS
		path  string
		code  int
		body  string
		cache string
	}{
		{"shell", built, "/", http.StatusOK, "<div id=app>", "no-cache"},
		{"asset", built, "/assets/app-1.js", http.StatusOK, "console.log", "immutable"},
		{"nested asset", built, "/assets/sub/x.css", http.StatusOK, "a{}", "immutable"},
		{"asset dir", built, "/assets/sub", http.StatusNotFound, "", ""},
		{"missing asset", built, "/assets/none.js", http.StatusNotFound, "", ""},
		{"index by name", built, "/index.html", http.StatusNotFound, "", ""},
		{"outside assets", built, "/.gitkeep", http.StatusNotFound, "", ""},
		{"traversal", built, "/assets/../index.html", http.StatusNotFound, "", ""},
		{"client route", built, "/entity/ticket/T-1", http.StatusNotFound, "", ""},
		{"unbuilt notice", fstest.MapFS{".gitkeep": {}}, "/", http.StatusOK, "no web client", ""},
		{"unbuilt asset", fstest.MapFS{".gitkeep": {}}, "/assets/app-1.js", http.StatusNotFound, "", ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			req := httptest.NewRequest(http.MethodGet, "/", http.NoBody)
			req.URL.Path = tc.path
			webRoot(tc.dist).ServeHTTP(rec, req)
			if rec.Code != tc.code {
				t.Fatalf("GET %s = %d, want %d", tc.path, rec.Code, tc.code)
			}
			if !strings.Contains(rec.Body.String(), tc.body) {
				t.Errorf("GET %s body = %q, want it to contain %q", tc.path, rec.Body.String(), tc.body)
			}
			if got := rec.Header().Get("Cache-Control"); !strings.Contains(got, tc.cache) {
				t.Errorf("GET %s Cache-Control = %q, want %q", tc.path, got, tc.cache)
			}
		})
	}
}

func TestDistFSIsTheEmbeddedBuild(t *testing.T) {
	if _, err := distFS().Open(".gitkeep"); err != nil {
		t.Fatalf("dist/.gitkeep is not embedded: %v", err)
	}
}
