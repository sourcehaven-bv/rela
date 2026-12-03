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

	v1 "github.com/Sourcehaven-BV/rela/pkg/apiwire/v1"
	"github.com/Sourcehaven-BV/rela/pkg/uihost/uiconf"
)

// PermSettingsEdit is the permission that saving the shared look needs.
const PermSettingsEdit = "settings:edit"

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
// read project data.
type Host struct {
	// Files reads the operator's custom/ directory. Names are relative to it.
	Files ProjectFiles
	// State returns the current configuration. Call it per request, because
	// data-entry.yaml is reloadable.
	State func() Snapshot
	// Look and Edit read and save the shared look of the UI.
	Look AppearanceReads
	Edit AppearanceWrites
	// Routes are UI API routes whose handlers the server builds.
	Routes []APIRoute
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
