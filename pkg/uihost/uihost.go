// Package uihost is the contract between rela's HTTP server and a web UI
// built outside rela (DEC-QN21QLD). The server mounts the UI's API routes
// inside its own router, so identity binding and the ACL run before every
// UI API handler. The UI reads the project only through [Host].
package uihost

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"time"

	v1 "github.com/Sourcehaven-BV/rela/pkg/apiwire/v1"
	"github.com/Sourcehaven-BV/rela/pkg/uihost/uiconf"
)

// PermSettingsEdit is the permission that saving the shared look needs.
const PermSettingsEdit = "settings:edit"

// HalyardPath is where a Halyard UI mounts its API ([UI.MountAPI]). rela
// stamps requests under it with the audit tool "halyard", and lets native
// Halyard clients skip the same-origin check there on a loopback dev-user
// server. Neither applies to a UI that mounts elsewhere.
const HalyardPath = "/api/halyard"

// UI is a web UI the server serves next to its API.
type UI interface {
	// Mount registers the UI's own path prefixes (such as /static/ and
	// /_custom/) on the outer mux. Those routes are not behind the JWT gate
	// or the ACL; only /api/ routes are. The Host allowlist (on a loopback
	// bind) still applies, the Origin check does not. So a handler mounted
	// here must serve only public assets and operator config, never entity
	// data, as `/` did before the UI moved out of httpapi.
	Mount(mux *http.ServeMux)
	// MountAPI registers the API routes only the UI calls on the /api/ mux,
	// behind the same identity binding, ACL request and no-store header as
	// every API route.
	MountAPI(mux *http.ServeMux)
	// Root is the `/` catch-all. The server adds the OpenAPI Link header.
	Root() http.Handler
	// EditorBundle returns the <rela-editor> script and stylesheet for
	// custom apps; nil when the UI has none.
	EditorBundle() (js, css []byte)
}

// Builder builds the UI over the host. The server calls it once per router.
type Builder func(Host) UI

// Host is what a [UI] may use from the server. Every func field is set;
// Routes may be empty. Host carries no entity, search or tracer reader:
// handlers on the outer mux run outside the ACL and must stay unable to
// read project data. API and Watch read project data only for a request
// that passed the server's /api/ identity edge, and refuse any other.
type Host struct {
	// Files reads the operator's custom/ directory. Names are relative to it.
	Files ProjectFiles
	// State returns the current configuration. Call it per request, because
	// app.yaml is reloadable.
	State func() Snapshot
	// Look and Edit read and save the shared look of the UI.
	Look AppearanceReads
	Edit AppearanceWrites
	// Routes are UI API routes whose handlers the server builds.
	Routes []APIRoute
	// API serves /api/v1 and the server's UI routes in process, for the
	// identity the request's context carries from the /api/ edge. It
	// refuses with 401 a context that did not pass that edge, passed it
	// more than [APIEdgeMaxAge] ago or carries an expired credential, and
	// with 405 a write from a context whose edge request was a read; no
	// handler runs. It never serves a UI's own MountAPI routes or the
	// event stream.
	// A Configure save or migration must run synchronously as the only
	// write of its UI request. The server suspends the enclosing write
	// count while the call waits for other writers to finish.
	API http.RoundTripper
	// Watch streams live changes to subs for the principal on ctx, which
	// must come from a request that passed the /api/ edge less than
	// [APIEdgeMaxAge] ago. It calls round once with every key when the
	// baseline is taken, then with the keys whose answers changed. Each
	// round gets a read-only context that carries the principal's identity
	// afresh, for use with API, and ends at the credential's expiry. Watch
	// returns nil when ctx ends, [ErrWatchExpired] when the credential
	// expires and [ErrWatchConfigChanged] when the configuration changes; a
	// refusal to start wraps [ErrWatchRefused]. It accepts every caller an
	// /api/v1/_events stream accepts, the anonymous one included; anonymous
	// callers count as one identity for the gantt cap, and the per-identity
	// total does not apply to them.
	Watch func(ctx context.Context, subs []LiveSub, round func(ctx context.Context, keys []string)) error
	// StreamKey returns a key for the principal the request's context
	// carries from the /api/ edge, equal for every request of that
	// principal, so a UI can cap the streams one principal holds open.
	// Every caller without a named user shares one key. It returns an error
	// for a context that did not pass the edge.
	StreamKey func(ctx context.Context) (string, error)
	// InternalError answers a 500. The cause goes to the server log, never
	// to the client.
	InternalError func(w http.ResponseWriter, r *http.Request, message string, err error)
}

// Snapshot is one loaded configuration.
type Snapshot struct {
	Config *uiconf.Config
	// Schema summarizes the metamodel for the settings page. Nil: never
	// returned by the server.
	Schema func() SchemaSummary
	// APIConfig is the API part of `/api/v1/_config` for request r. The UI
	// adds the keys it owns. Nil: never returned by the server.
	APIConfig func(r *http.Request) v1.Config
}

// SchemaSummary is the part of the metamodel the settings page shows.
type SchemaSummary struct {
	EntityTypes []string
	// Properties are merged by name across entity types.
	Properties []PropertySummary
	Relations  []RelationSummary
}

// PropertySummary is one property name and its allowed values.
type PropertySummary struct {
	Name   string
	Type   string
	Values []string
}

// RelationSummary is one relation type and its target types.
type RelationSummary struct {
	Name        string
	Label       string
	TargetTypes []string
}

// APIEdgeMaxAge is how long after a request passed the /api/ edge its
// context may still call [Host.API]. A long-lived stream calls API with the
// contexts [Host.Watch] hands to round, never with its own.
const APIEdgeMaxAge = time.Minute

// LiveSub is one live subscription of [Host.Watch]: a key the round names
// and the GET path under /api/v1 it watches, as PUT
// /api/v1/_events/{conn}/subscriptions takes them.
type LiveSub struct {
	Key  string
	Path string
}

// Errors of [Host.Watch]. After ErrWatchConfigChanged a UI may watch again
// with subscriptions for the new configuration; after ErrWatchExpired it
// needs a new credential.
var (
	ErrWatchRefused       = errors.New("live watch refused")
	ErrWatchExpired       = errors.New("live watch: the credential expired")
	ErrWatchConfigChanged = errors.New("live watch: the configuration changed")
)

// ProjectFiles reads the operator's custom/ files. Names use forward
// slashes; the server rejects any name that leaves the directory or has a
// segment starting with a dot.
type ProjectFiles interface {
	Open(ctx context.Context, name string) (fs.File, error)
	Stat(ctx context.Context, name string) (fs.FileInfo, error)
}

// APIRoute is one UI API route whose handler the server builds.
type APIRoute struct {
	Pattern string
	Handler http.Handler
}

// AppearanceReads reads the shared look of the UI.
type AppearanceReads struct {
	// Logo returns the logo bytes and extension; ext is "" when none is set.
	Logo         func() (b []byte, ext string)
	LogoURL      func() *string
	UserPalette  func() *uiconf.PaletteConfig
	UserDefaults func() *uiconf.UserDefaults
}

// AppearanceWrites saves the shared look of the UI. The look is one value
// for every principal, so each save refuses with [ErrSettingsEditForbidden]
// unless PermitsEdit allows the principal on ctx. A handler checks
// PermitsEdit first to refuse before it reads the body.
type AppearanceWrites struct {
	PermitsEdit func(ctx context.Context) bool
	// SaveLogo returns the URL of the logo it saved.
	SaveLogo     func(ctx context.Context, b []byte, ext string) (url string, err error)
	DeleteLogo   func(ctx context.Context) error
	SavePalette  func(ctx context.Context, p *uiconf.PaletteConfig) error
	SaveDefaults func(ctx context.Context, ud *uiconf.UserDefaults) error
}

// ErrSettingsEditForbidden is the error of a save in [AppearanceWrites] by
// a principal without [PermSettingsEdit], or on a read-only instance.
var ErrSettingsEditForbidden = errors.New("saving the settings needs the " + PermSettingsEdit + " permission")

// ErrLogoTooLarge is the error of [AppearanceWrites.SaveLogo] for more than
// [MaxUserLogoBytes].
var ErrLogoTooLarge = fmt.Errorf("logo exceeds %d bytes", MaxUserLogoBytes)

// ErrInvalidPalette wraps the validation failure of
// [AppearanceWrites.SavePalette], which maps to 400.
var ErrInvalidPalette = errors.New("invalid palette")
