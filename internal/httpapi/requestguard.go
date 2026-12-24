package httpapi

import (
	"errors"
	"net/http"

	"github.com/Sourcehaven-BV/rela/internal/dataentryconfig"
)

// requestGuard is what [App] knows about who may send a request and as whom:
// the Host and Origin allowlists, the principal resolver and the verified-JWT
// gate. The setters run before [App.NewRouter], which installs the middleware;
// the fields do not change while requests are served.
type requestGuard struct {
	// security holds the configured Host/Origin allowlists. Set via
	// SetSecurityConfig before NewRouter; nil disables the middlewares
	// (only sensible in unit tests where no HTTP layer is exercised).
	security *security

	// principalResolver is the per-request audit Principal resolver.
	// Set via SetPrincipalResolver before NewRouter; nil falls back
	// to defaultPrincipalResolver (Tool=data-entry, User=unknown).
	// cmd/rela-server chains an env resolver + a header resolver
	// here when --principal-header is set.
	principalResolver PrincipalResolver

	// jwtGate, when non-nil, enforces fail-closed verified-JWT identity on
	// the data API: every /api/ request must carry a valid assertion or is
	// denied 401. Set via SetJWTGate before NewRouter. Mutually exclusive
	// with a header/env principal chain — cmd/rela-server refuses to start
	// with both, so a JWT failure can never downgrade to a spoofable header.
	jwtGate *JWTGateConfig

	// principalHeader is the name of the HTTP header that carries the
	// principal identity (the --principal-header flag value), or ""
	// when no header is configured. Used by noCacheMiddleware to emit
	// `Vary: <header>` on /api/ responses — under ACL those responses
	// are per-principal, and a shared cache keyed only on the URL
	// would serve principal A's filtered list to principal B
	// (TKT-VMD8 AC10, RR-VDTW). Set via SetPrincipalHeader before
	// NewRouter.
	principalHeader string
}

// SetSecurityConfig configures the HTTP security middlewares applied by
// NewRouter. It must be called before NewRouter.
func (g *requestGuard) SetSecurityConfig(cfg SecurityConfig) error {
	s, err := newSecurity(cfg)
	if err != nil {
		return err
	}
	g.security = s
	return nil
}

// SetPrincipalResolver installs a custom [PrincipalResolver] used by
// the router's audit-stamp middleware. Must be called before
// [App.NewRouter]; later changes do not affect built routers.
// cmd/rela-server chains [EnvPrincipalResolver] and [HeaderPrincipalResolver]
// so `$RELA_DEV_USER` overrides the header, which overrides the
// default. Passing nil restores [defaultPrincipalResolver] behavior.
func (g *requestGuard) SetPrincipalResolver(r PrincipalResolver) {
	g.principalResolver = r
}

// SetPrincipalHeader records the name of the HTTP header that carries
// the principal identity so API responses can declare `Vary` on it.
// Call alongside [App.SetPrincipalResolver] (before [App.NewRouter])
// when wiring a [HeaderPrincipalResolver]; leave unset otherwise.
func (g *requestGuard) SetPrincipalHeader(name string) {
	g.principalHeader = name

	dataentryconfig.ForbidWebhookHeader(name)
}

// SetJWTGate enables fail-closed verified-JWT identity. Must be called before
// [App.NewRouter]. Every [isAPIPath] request must then carry an assertion that
// verifies, or it is denied 401 (see [requireVerifiedJWT]). It replaces the
// principal resolver for API requests, so callers must not also install a
// header/env chain via [App.SetPrincipalResolver].
// It returns an error when a required field such as HeaderName is missing.
// A typed-nil verifier cannot be detected here; callers must not pass one.
func (g *requestGuard) SetJWTGate(cfg JWTGateConfig) error {
	if cfg.Verifier == nil {
		return errors.New("dataentry: jwt gate requires a non-nil Verifier")
	}
	if cfg.HeaderName == "" {
		return errors.New("dataentry: jwt gate requires a non-empty HeaderName")
	}
	g.jwtGate = &cfg
	return nil
}

// noCacheMiddleware sets no-cache headers on dynamic responses so browsers
// fetch fresh data after a reload. /static/ bypasses it.
//
// API responses are per-principal: when a principal header is configured,
// `Vary` names it so a cache that ignores no-store still keys on identity.
func (g *requestGuard) noCacheMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-cache, no-store, must-revalidate")
		if g.principalHeader != "" {
			w.Header().Add("Vary", g.principalHeader)
		}
		next.ServeHTTP(w, r)
	})
}

// allowFullScriptDetail asks the security layer whether r is
// trusted enough for the rich envelope. Defaults to false when no
// security has been wired (unit tests that bypass NewRouter), which
// keeps tests honest about exercising the gate.
func (g *requestGuard) allowFullScriptDetail(r *http.Request) bool {
	if g.security == nil {
		return false
	}
	return g.security.AllowFullScriptDetail(r)
}
