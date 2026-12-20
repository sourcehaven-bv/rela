// Package relaserver is the rela-server program as a library. [Main] parses
// rela-server's flags and environment, opens the project and serves the API
// until ctx ends or the process gets SIGINT or SIGTERM.
//
// A server without [WithUI] is API-only: `/` answers a pointer to the API and
// co-editing is off. The data-entry module passes its UI through the options,
// so rela itself builds without the SPA (DEC-QN21QLD).
//
// Main configures process-wide state (the default logger, command
// confinement, signal handling), so call it once per process.
package relaserver

import (
	"context"
	"errors"
	"net/http"

	"github.com/Sourcehaven-BV/rela/pkg/uihost"
)

// Option configures [Main].
type Option func(*uiOptions)

// uiOptions is what the options set. Nil ui means an API-only server.
type uiOptions struct {
	ui          uihost.Builder
	uiSet       bool
	check       func(context.Context, string) error
	buildID     string
	collabSet   bool
	tenantShell func(dataEntryYAML []byte) http.Handler
	shellSet    bool
}

// WithProjectCheck lets a UI reject incompatible configuration before
// service discovery, migrations or background jobs.
func WithProjectCheck(check func(context.Context, string) error) Option {
	return func(o *uiOptions) { o.check = check }
}

// WithUI serves the web UI that b builds next to /api/v1. Every UI route
// mounts inside rela's router, behind the same identity chain as the API.
// Co-editing needs [WithCollab] as well; in tenant mode the page before a
// tenant is chosen needs [WithTenantShell], else it is the API pointer.
// Nil: rejected — Main exits 2.
func WithUI(b uihost.Builder) Option {
	return func(o *uiOptions) { o.ui, o.uiSet = b, true }
}

// WithCollab turns co-editing on and admits only clients of the SPA build
// buildID. It needs [WithUI]. Empty: rejected — Main exits 2, because the
// relay would admit every build.
func WithCollab(buildID string) Option {
	return func(o *uiOptions) { o.buildID, o.collabSet = buildID, true }
}

// WithTenantShell sets the page tenant mode serves outside /api/ before a
// tenant is chosen. rela passes the shared app.yaml, or nil when the
// project has none. It needs [WithUI]. Nil: rejected — Main exits 2.
func WithTenantShell(shell func(dataEntryYAML []byte) http.Handler) Option {
	return func(o *uiOptions) { o.tenantShell, o.shellSet = shell, true }
}

// errOption is returned for an option combination Main refuses.
var errOption = errors.New("invalid relaserver option")

// newUIOptions applies opts and checks them.
func newUIOptions(opts []Option) (uiOptions, error) {
	var o uiOptions
	for _, opt := range opts {
		opt(&o)
	}
	switch {
	case o.uiSet && o.ui == nil:
		return o, errors.Join(errOption, errors.New("WithUI: nil builder"))
	case o.collabSet && o.buildID == "":
		return o, errors.Join(errOption, errors.New("WithCollab: empty build id"))
	case o.collabSet && o.ui == nil:
		return o, errors.Join(errOption, errors.New("WithCollab needs WithUI"))
	case o.shellSet && o.tenantShell == nil:
		return o, errors.Join(errOption, errors.New("WithTenantShell: nil shell"))
	case o.shellSet && o.ui == nil:
		return o, errors.Join(errOption, errors.New("WithTenantShell needs WithUI"))
	}
	return o, nil
}

// shell returns the UI's tenant-free page for dataEntryYAML, or nil without
// one.
func (o uiOptions) shell(dataEntryYAML []byte) http.Handler {
	if o.tenantShell == nil {
		return nil
	}
	return o.tenantShell(dataEntryYAML)
}
