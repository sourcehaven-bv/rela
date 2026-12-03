// Package halyardui is a rela web UI built on the Halyard contract: the
// server builds every page from the operator's config and rela's REST
// answers, and generic Halyard clients render them. It plugs into rela's
// router as a [uihost.UI] and serves the Halyard HTTP binding at [Prefix]
// on the /api/ mux, so identity binding and the ACL run before it. It reads
// and writes the project only through uihost.Host.API and Host.Watch, and
// imports only rela's public packages.
package halyardui

import (
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/vloothuis-lieuwes/halyard/go/server"

	"github.com/Sourcehaven-BV/rela/internal/halyardui/pages"
	"github.com/Sourcehaven-BV/rela/internal/halyardui/source"
	"github.com/Sourcehaven-BV/rela/pkg/uihost"
)

// Prefix is the path under which the UI serves the Halyard HTTP binding.
const Prefix = "/api/halyard"

// heartbeat is the interval of a stream's SSE comments.
const heartbeat = 15 * time.Second

// maxStreams caps the streams one server holds open at once.
const maxStreams = 1024

// Builder returns the [uihost.Builder] of the Halyard UI.
func Builder() uihost.Builder {
	return func(h uihost.Host) uihost.UI {
		ui, err := New(h)
		// coverage-ignore-start: panic-invariant: the server sets every Host field
		if err != nil {
			panic(err)
		}
		// coverage-ignore-end
		return ui
	}
}

// UI is the Halyard UI for one server. It implements [uihost.UI].
type UI struct {
	api http.Handler
}

// New builds the UI over h. Nil: h.API, h.Watch and h.State are rejected,
// because the first page would fail without them.
func New(h uihost.Host) (*UI, error) {
	if h.API == nil || h.Watch == nil || h.State == nil {
		return nil, errors.New("halyardui.New: Host.API, Host.Watch and Host.State are required")
	}
	src, err := source.New(h.API)
	if err != nil {
		return nil, err
	}
	router, err := pages.New(src, src)
	if err != nil {
		return nil, err
	}
	hub := &server.Hub{}
	p, err := newProvider(h.State, router, liveBridge{watch: h.Watch, hub: hub})
	if err != nil {
		return nil, err
	}
	binding, err := server.Handler(p, server.Options{Hub: hub, Heartbeat: heartbeat, Logger: slog.Default()})
	if err != nil {
		return nil, err
	}
	return &UI{api: guard(http.StripPrefix(Prefix, binding), newStreamLimit(maxStreams), 2*heartbeat)}, nil
}

// Mount registers nothing: the web client ships separately.
func (u *UI) Mount(*http.ServeMux) {}

// MountAPI registers the Halyard binding on the router's /api/ mux.
func (u *UI) MountAPI(mux *http.ServeMux) {
	mux.Handle(Prefix+"/", u.api)
}

// Root answers a short notice: the web client is not part of this build.
func (u *UI) Root() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = w.Write([]byte("rela Halyard UI: the Halyard API is at " + Prefix + "/. The web client ships separately.\n"))
	})
}

// EditorBundle returns nil: the Halyard UI has no <rela-editor> bundle.
func (u *UI) EditorBundle() (js, css []byte) { return nil, nil }
