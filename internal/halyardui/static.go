package halyardui

import (
	"embed"
	"io/fs"
	"net/http"
	"strings"
)

// webDist embeds the built web client (`just build-halyard-web`). Git tracks
// only dist/.gitkeep, so a build without the client still compiles and
// serves [notice] at `/`.
//
//go:embed all:web/dist
var webDist embed.FS

const (
	shellFile    = "index.html"
	assetsPrefix = "assets/"
)

// notice answers `/` in a build without the web client.
const notice = "rela Halyard UI: the Halyard API is at " + Prefix + "/. This build has no web client; " +
	"run `just build-halyard-web` and rebuild.\n"

// webRoot serves the client in dist: the shell at `/` and the hashed files
// under /assets/. Every other path is a 404, because the client keeps its
// page path in the URL fragment. Without a shell in dist it serves [notice].
func webRoot(dist fs.FS) http.Handler {
	if _, err := fs.Stat(dist, shellFile); err != nil {
		return http.HandlerFunc(serveNotice)
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name := strings.TrimPrefix(r.URL.Path, "/")
		switch {
		case name == "":
			w.Header().Set("Cache-Control", "no-cache")
			http.ServeFileFS(w, r, dist, shellFile)
		case strings.HasPrefix(name, assetsPrefix) && isFile(dist, name):
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
			http.ServeFileFS(w, r, dist, name)
		default:
			http.NotFound(w, r)
		}
	})
}

func serveNotice(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	_, _ = w.Write([]byte(notice))
}

func isFile(fsys fs.FS, name string) bool {
	if !fs.ValidPath(name) {
		return false
	}
	st, err := fs.Stat(fsys, name)
	return err == nil && st.Mode().IsRegular()
}

func distFS() fs.FS {
	sub, err := fs.Sub(webDist, "web/dist")
	// coverage-ignore-start: defensive: fs.Sub on the compile-time embed.FS with a literal path cannot fail
	if err != nil {
		return webDist
	}
	// coverage-ignore-end
	return sub
}
