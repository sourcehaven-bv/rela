package relaserver

import (
	"context"
	"errors"
	goflag "flag"
	"fmt"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"net/http/pprof"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/Sourcehaven-BV/rela/internal/acl"
	"github.com/Sourcehaven-BV/rela/internal/appbuild"
	"github.com/Sourcehaven-BV/rela/internal/cmdexec"
	"github.com/Sourcehaven-BV/rela/internal/httpapi"
	"github.com/Sourcehaven-BV/rela/internal/jwtauth"
	"github.com/Sourcehaven-BV/rela/internal/principal"
	"github.com/Sourcehaven-BV/rela/internal/script"
	"github.com/Sourcehaven-BV/rela/internal/tenanthost"
)

// stringSliceFlag collects repeated -allowed-origin values.
type stringSliceFlag []string

func (s *stringSliceFlag) String() string     { return strings.Join(*s, ",") }
func (s *stringSliceFlag) Set(v string) error { *s = append(*s, v); return nil }

// serverFlags collects every command-line flag for rela-server.
// Extracting this lets main() stay under the funlen budget while
// keeping flag definitions in one readable block.
type serverFlags struct {
	projectDir        string
	port              string
	bind              string
	allowedOrigins    stringSliceFlag
	verbose           bool
	quiet             bool
	accessLog         string
	queryCeiling      int64
	debugPprof        string
	principalHeader   string
	readOnly          bool
	unconfinedCommand bool
	// sandboxReadPaths holds the operator's read paths per cmdexec.Purpose.
	sandboxReadPaths map[cmdexec.Purpose]*string
	// remoteMCP is the -mcp flag's say on serving the MCP endpoint over
	// HTTP at httpapi.MCPPath, and remoteMCPEnv the raw $RELA_MCP.
	// wireRemoteMCP combines both with `remote_mcp.enabled` in
	// .rela/config.yaml. Off by default; requires the JWT identity flags
	// below (httpapi refuses to enable it otherwise — the endpoint is
	// CSRF-exempt, and that is only sound while rela verifies a bearer token
	// itself).
	remoteMCP    toggle
	remoteMCPEnv string
	// allowUnauthCommands opts a network bind back into ungated command
	// execution when there is no acl.yaml. Off by default: a non-loopback bind
	// with no policy refuses commands. See docs/server-security.md.
	allowUnauthCommands bool
	// JWT identity: verify a signed-JWT assertion from an OIDC proxy against its
	// JWKS and stamp the verified subject as the principal. Provider-agnostic
	// (Pratique, oauth2-proxy, Pomerium, ...). All three of issuer/audience/jwks
	// must be set to enable; empty ⇒ disabled.
	jwtIssuer   string
	jwtAudience string
	jwtJWKSURL  string
	jwtHeader   string
	// Inbound-IdP webhook: verify a signed-JWT webhook body (same JWKS/issuer as
	// the identity JWT, but its OWN audience) and dispatch to a named action that
	// provisions a person entity. Both must be set to enable; empty ⇒ disabled.
	// Requires the JWT identity flags above (the webhook reuses that JWKS).
	webhookAudience string
	webhookAction   string
	// configEditing mounts the Configure API (TKT-F5NGMG): principals
	// holding config:edit may change schema.yaml and app.yaml from
	// the browser. Off by default; see [validateConfigEditing].
	configEditing bool
	// tenant holds the tenant-mode switch and limits (TKT-HF5KE12).
	tenant tenantFlags
	// aiConfig is the server-wide ai.yaml for projects without their own.
	aiConfig string
	// ui is set by Main from its options, not by a flag.
	ui uiOptions
}

// coverage-ignore-func: flag wiring — exercised at startup, not in tests
// coverage-ignore-start: main-or-wiring: flag/DI startup wiring on Main's flag set and the process env,
// exercised only at process
// start
// registerIdentityFlags registers the JWT identity and inbound-IdP webhook
// flags on f.
func registerIdentityFlags(flag *goflag.FlagSet, f *serverFlags) {
	// JWT identity flags (env fallbacks $RELA_JWT_*). Verifying a SIGNED assertion
	// is safer than --principal-header (which merely trusts the proxy set a header).
	flag.StringVar(&f.jwtIssuer, "jwt-issuer", os.Getenv("RELA_JWT_ISSUER"),
		"Expected issuer (iss) of the identity JWT. Set with -jwt-audience and -jwt-jwks-url to "+
			"enable cryptographic principal verification.")
	flag.StringVar(&f.jwtAudience, "jwt-audience", os.Getenv("RELA_JWT_AUDIENCE"),
		"Expected audience (aud) of the identity JWT — this server's id, per the proxy config.")
	flag.StringVar(&f.jwtJWKSURL, "jwt-jwks-url", os.Getenv("RELA_JWT_JWKS_URL"),
		"HTTPS URL of the proxy's JWKS, used to verify the identity JWT's ES256 signature.")
	flag.StringVar(&f.jwtHeader, "jwt-header", envOr("RELA_JWT_HEADER", "X-Auth-Assertion"),
		"Request header carrying the signed identity JWT (a leading 'Bearer ' is stripped). "+
			"Point it at whatever your proxy injects, e.g. Authorization.")
	// Inbound-IdP webhook flags (env fallbacks $RELA_WEBHOOK_*). Enable POST
	// /webhooks/idp: a signed-JWT callback that provisions a user via an action.
	flag.StringVar(&f.webhookAudience, "webhook-audience", os.Getenv("RELA_WEBHOOK_AUDIENCE"),
		"Expected audience (aud) of an inbound IdP webhook JWT — distinct from -jwt-audience so an "+
			"identity assertion can't be replayed as a webhook. Set with -webhook-action to enable "+
			"POST /webhooks/idp. Reuses the -jwt-issuer/-jwt-jwks-url trust root.")
	flag.StringVar(&f.webhookAction, "webhook-action", envOr("RELA_WEBHOOK_ACTION", ""),
		"Name of the action a verified IdP webhook dispatches to (e.g. idp-sync). The action "+
			"receives event/user_id/org_id as params and provisions the user.")
}

func parseFlags(args []string) (f *serverFlags, code int) {
	f = &serverFlags{}
	flag := goflag.NewFlagSet(args[0], goflag.ContinueOnError)
	flag.StringVar(&f.projectDir, "project", ".", "Path to the rela project directory")
	flag.StringVar(&f.port, "port", "8080", "HTTP port to listen on")
	flag.StringVar(&f.bind, "bind", "127.0.0.1",
		"Network interface to bind to. Defaults to loopback. Use 0.0.0.0 to expose on the LAN (see docs/server-security.md).")
	flag.Var(&f.allowedOrigins, "allowed-origin",
		"Extra origin permitted to call the API (repeatable). Used for dev servers like Vite on http://localhost:5173.")
	flag.BoolVar(&f.verbose, "verbose", false, "Verbose (debug) logging")
	flag.BoolVar(&f.quiet, "quiet", false, "Quiet (warn-only) logging")
	flag.StringVar(&f.accessLog, "access-log", "",
		"Log one line per request: =stderr, or =syslog (tag "+accessLogTag+"). Fields: method, path and query "+
			"(as shapes: ids and data masked), status, wall_ms, queries, db_ms. Independent of --verbose/--quiet; unlike --verbose it logs no SQL.")
	flag.Int64Var(&f.queryCeiling, "query-ceiling", httpapi.DefaultQueryCeiling,
		"Log a warning for a GET request that runs more than this many database statements, naming the "+
			"statement it repeated most. 0 turns it off. Only database backends count statements.")
	flag.StringVar(&f.debugPprof, "debug-pprof", "",
		"If set, serve net/http/pprof on this loopback address (e.g. 127.0.0.1:6060). "+
			"Diagnostic only. Refuses to bind to non-loopback addresses.")
	flag.StringVar(&f.principalHeader, "principal-header", "",
		"HTTP header to read for audit Principal.User (e.g. X-Forwarded-User). "+
			"Default empty: do not read any header. Operators can override per-process via "+
			"$RELA_DEV_USER (wins over the header). "+
			"WARNING: the header is only as trustworthy as the upstream proxy that sets it. "+
			"See docs/server-security.md.")
	flag.BoolVar(&f.readOnly, "read-only", false,
		"Refuse all writes. Useful for demos, maintenance windows, "+
			"observe-only deployments, and post-incident forensic mode. "+
			"Also enabled by RELA_READ_ONLY=1.")
	registerCommandFlags(flag, f)
	f.remoteMCPEnv = os.Getenv(remoteMCPEnv)
	flag.Var(toggleFlag{&f.remoteMCP}, "mcp",
		"Serve the Model Context Protocol endpoint over HTTP at /api/v1/_mcp, "+
			"so AI assistants can reach a deployed rela the same way `rela mcp` "+
			"serves a local one. Off by default. REQUIRES the -jwt-* identity "+
			"flags: the endpoint must be CSRF-exempt (MCP clients send no Origin), "+
			"which is only sound while rela verifies a bearer token itself — "+
			"startup is refused otherwise. Every tool call runs as the requesting "+
			"principal and is ACL-gated like any other API request. Also enabled "+
			"by RELA_MCP=1 or remote_mcp.enabled: true in .rela/config.yaml. "+
			"-mcp=false, RELA_MCP=0 or remote_mcp.enabled: false turns it off, "+
			"and an off from any of them wins. See docs/mcp-server.md.")
	flag.BoolVar(&f.allowUnauthCommands, "allow-unauthenticated-commands",
		os.Getenv("RELA_ALLOW_UNAUTHENTICATED_COMMANDS") == "1",
		"Allow configured commands to run WITHOUT access control on a non-loopback "+
			"bind that has no acl.yaml. Off by default: such a bind refuses command "+
			"execution, because a command runs an arbitrary shell script for any "+
			"reachable client. Only for a single-user deployment isolated at another "+
			"layer (Docker port-publishing, a host firewall, or a reverse proxy that "+
			"authenticates). Loopback binds and deployments with an acl.yaml never "+
			"need this. See docs/server-security.md. Also enabled by "+
			"RELA_ALLOW_UNAUTHENTICATED_COMMANDS=1.")
	registerIdentityFlags(flag, f)
	registerTenantFlags(flag, &f.tenant)
	registerAIFlags(flag, f)
	flag.BoolVar(&f.configEditing, "config-editing", os.Getenv("RELA_CONFIG_EDITING") == "1",
		"Let principals holding the config:edit permission change the data model and "+
			"screens (schema.yaml, app.yaml) from the browser. A save rewrites the "+
			"files, runs the data migration it needs, and switches the running server over. "+
			"Requires an acl.yaml and an identity source; refused with --read-only and on "+
			"the sqlite and postgres builds. Also enabled by RELA_CONFIG_EDITING=1.")
	// Note: there is no --database-url flag, and must not be. The postgres
	// build takes the DSN from $RELA_DATABASE_URL (or, for an embedding
	// caller, appbuild.WithDatabaseURL) — never from argv, so the credential
	// cannot land in process listings or shell history.
	// See appbuild.Config.DatabaseURL.
	if err := flag.Parse(args[1:]); err != nil {
		if errors.Is(err, goflag.ErrHelp) {
			return nil, 0
		}
		return nil, 2
	}
	if err := refuseExtraArgs(flag.Args()); err != nil {
		fmt.Fprintln(os.Stderr, "rela-server:", err)
		return nil, 2
	}
	if os.Getenv("RELA_READ_ONLY") == "1" {
		f.readOnly = true
	}
	if err := checkAccessLogDest(f.accessLog); err != nil {
		fmt.Fprintln(os.Stderr, "rela-server:", err)
		return nil, 2
	}
	return f, 0
}

// registerAIFlags registers the server-wide AI provider flag on f.
func registerAIFlags(flag *goflag.FlagSet, f *serverFlags) {
	flag.StringVar(&f.aiConfig, "ai-config", os.Getenv("RELA_AI_CONFIG"),
		"Path to an ai.yaml used by projects that have no .rela/ai.yaml of their own. "+
			"Name the API key with api_key_env. In tenant mode it is withheld from tenants "+
			"unless -tenant-shared-host-config is set. Also RELA_AI_CONFIG.")
}

// coverage-ignore-end

// discoverOptions maps server flags to appbuild options. --read-only injects a
// read-only ACL. The postgres DSN is not an option here — it is read from
// $RELA_DATABASE_URL by appbuild.Discover (env-only, never a flag).
func discoverOptions(f *serverFlags) []appbuild.Option {
	// A long-lived process, so background automation actions use the queue.
	opts := []appbuild.Option{appbuild.WithBackgroundAutomationJobs()}
	if f.readOnly {
		opts = append(opts, appbuild.WithACL(acl.ReadOnlyACL{}))
	}
	if f.aiConfig != "" {
		opts = append(opts, appbuild.WithServerAIConfig(f.aiConfig))
	}
	// Tenant mode withholds the one .rela directory's secrets and ai.yaml
	// from every tenant unless the operator shares them (TKT-3RWQ1PK).
	if f.tenant.enabled {
		opts = append(opts, tenantProfile(f.tenant).Options()...)
	}
	return opts
}

// discoverProject resolves the project dir and builds the services. On the
// filesystem build a Configure save calls it again, with
// [appbuild.WithInMemorySearch], to build services over the new files while
// the old ones still serve. The SQLite and memory builds rebuild over the
// open store in configure_shared.go instead.
//
// It refuses a schema that [appbuild.RequireSyncBackend] rejects. The
// SQLite and memory rebuild runs the same check itself, so a schema saved
// from the browser cannot enable sync on a backend that refuses it at
// startup.
func discoverProject(f *serverFlags, extra ...appbuild.Option) (*appbuild.Services, error) {
	absDir, err := filepath.Abs(f.projectDir)
	if err != nil {
		return nil, fmt.Errorf("invalid project dir: %w", err)
	}
	if f.ui.check != nil {
		if checkErr := f.ui.check(context.Background(), absDir); checkErr != nil {
			return nil, checkErr
		}
	}
	svc, err := appbuild.Discover(absDir, script.NewEngine(), append(discoverOptions(f), extra...)...)
	if err != nil {
		return nil, err
	}
	if err = appbuild.RequireSyncBackend(svc); err != nil {
		closeServices(svc)
		return nil, err
	}
	return svc, nil
}

// applyCommandConfinement records the host-level command-confinement decision
// and the operator's sandbox read paths before any runner is built, warning once
// (like a disabled attachment scan) when commands will run unconfined.
func applyCommandConfinement(unconfined bool, readPaths map[cmdexec.Purpose]*string) {
	// The paths in effect are logged by the "external command confinement"
	// line (Runner.Describe); only a path that is missing or cannot be checked is reported here.
	for purpose, paths := range readPaths {
		for _, p := range cmdexec.SetHostReadOnly(purpose, cmdexec.ParseReadPaths(*paths)) {
			switch _, err := os.Stat(p); {
			case errors.Is(err, fs.ErrNotExist):
				slog.Warn("sandbox read path does not exist; commands will not see it until it does",
					"path", p, "purpose", purpose)
			case err != nil:
				slog.Warn("sandbox read path cannot be checked; commands may not see it",
					"path", p, "purpose", purpose, "err", err)
			}
		}
	}
	if cmdexec.SetUnconfinedByDefault(unconfined) {
		slog.Warn("external commands run UNCONFINED (--unconfined-commands / " +
			"RELA_UNCONFINED_COMMANDS=1): scan/transform/export run third-party " +
			"parsers on untrusted input with no sandbox. Ensure isolation is " +
			"provided at another layer.")
	}
}

// envOr returns $key, or def when unset/empty.
func envOr(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

// identityMode is the identity source the server runs with. The two modes are
// mutually exclusive by construction — see [validateIdentityFlags].
type identityMode int

const (
	// identityHeader is the legacy chain: $RELA_DEV_USER, then the
	// proxy-trusted --principal-header, then "unknown". Fails OPEN by design
	// (an absent header yields "unknown", not a denial) and is unchanged.
	identityHeader identityMode = iota
	// identityJWT is fail-closed verified-JWT identity. Every API request must
	// carry an assertion that verifies, or it is denied.
	identityJWT
)

// validateIdentityFlags classifies the configured identity sources, returning an
// error when they conflict.
//
// **Why JWT identity is exclusive.** Layering a verified JWT over a plain header
// in one resolver chain means a JWT verification failure falls THROUGH to the
// spoofable header. Anyone able to disrupt JWKS reachability — network egress,
// DNS, an IdP outage — thereby converts the server from verified identity to
// trusted-header identity, and it keeps serving as if nothing changed. That is an
// attacker-triggerable auth downgrade, so the combination is refused at startup
// rather than warned about: the downgrade happens per-request, long after anyone
// is reading startup logs. The same reasoning applies to $RELA_DEV_USER,
// which would override a cryptographically proven subject with an env var.
//
// envUser is passed in rather than read from the environment so this stays a pure
// function — the caller owns both the lookup and the exit.
func validateIdentityFlags(f *serverFlags, envUser string) (identityMode, error) {
	set := 0
	for _, v := range []string{f.jwtIssuer, f.jwtAudience, f.jwtJWKSURL} {
		if v != "" {
			set++
		}
	}
	switch set {
	case 0:
		return identityHeader, nil
	case 3: // fully configured — checked against the other sources below
	default:
		// A partially-configured JWT used to silently disable identity, leaving a
		// server the operator believes is authenticating when it is not.
		return identityHeader, errors.New("jwt identity requires all of " +
			"-jwt-issuer, -jwt-audience and -jwt-jwks-url (or none)")
	}

	if f.principalHeader != "" {
		return identityHeader, errors.New("-jwt-* and -principal-header are mutually " +
			"exclusive: a JWT verification failure would fall through to the " +
			"spoofable header, downgrading verified identity. Choose one. " +
			"See docs/server-security.md")
	}
	if envUser != "" {
		return identityHeader, fmt.Errorf("$%s cannot be set with -jwt-*: it would "+
			"override the cryptographically verified subject. Unset it, or run "+
			"without JWT identity. See docs/server-security.md",
			httpapi.EnvDataEntryUserVar)
	}
	if f.jwtHeader == "" {
		// An empty header name reads every assertion as absent, so the server
		// would boot clean and then deny every API request. Fail-closed, but
		// silently — catch it here where the cause is obvious.
		return identityHeader, errors.New("-jwt-header must not be empty when jwt identity is enabled")
	}
	return identityJWT, nil
}

// hasIdentitySource reports whether a request can carry a user identity: JWT
// identity, a principal header, or $RELA_DEV_USER. The env resolver
// trims the value, so a blank one counts as unset.
func hasIdentitySource(mode identityMode, f *serverFlags, envUser string) bool {
	return mode == identityJWT || f.principalHeader != "" || strings.TrimSpace(envUser) != ""
}

// warnUnidentifiedACL reports whether the server would refuse every /api/
// request with 401 unauthenticated: ACL is configured, but there is no
// identity source, so every caller is "unknown" (TKT-QR1VTP).
func warnUnidentifiedACL(mode identityMode, f *serverFlags, envUser string, hasACL bool) bool {
	return hasACL && !hasIdentitySource(mode, f, envUser)
}

// wirePrincipalResolvers installs the identity source on the app, per mode.
//
// identityHeader keeps the legacy chain: $RELA_DEV_USER, then the plain
// header, then "unknown". identityJWT installs the fail-closed gate INSTEAD of a
// resolver chain — the JWT resolver is deliberately not chained, because with a
// single exclusive source there is nothing to fall through to.
//
// coverage-ignore-func: startup wiring — the decision it acts on is validateIdentityFlags.
// coverage-ignore-start: main-or-wiring: wiring that installs the identity source on the app; the
// pure decision it acts on (validateIdentityFlags) is tested separately
func wirePrincipalResolvers(
	app *httpapi.App, f *serverFlags, verifier tenanthost.AssertionVerifier, mode identityMode,
) error {
	if mode == identityJWT {
		if verifier == nil {
			// Unreachable: identityJWT implies all three JWT flags are set, so
			// buildIdentityVerifier either returned a verifier or exited. Checked
			// anyway because the alternative — storing a nil verifier behind a
			// non-nil interface — panics on the first request instead of here.
			return errors.New("jwt identity selected but no verifier was built")
		}
		if err := app.SetJWTGate(httpapi.JWTGateConfig{
			Verifier:   verifier,
			HeaderName: f.jwtHeader,
			// Injected as a predicate so httpapi needn't import jwtauth.
			KeysUnavailable: func(err error) bool {
				return errors.Is(err, jwtauth.ErrKeysUnavailable)
			},
		}); err != nil {
			return fmt.Errorf("enable jwt identity: %w", err)
		}
		// Vary on the assertion header: under ACL, API responses are
		// per-principal (TKT-VMD8), and the assertion determines the principal.
		app.SetPrincipalHeader(f.jwtHeader)
		return nil
	}

	app.SetPrincipalResolver(httpapi.ChainResolvers(
		httpapi.EnvPrincipalResolver(),
		httpapi.HeaderPrincipalResolver(f.principalHeader),
	))
	app.SetPrincipalHeader(f.principalHeader)
	return nil
}

// coverage-ignore-end

// buildIdentityVerifier builds the shared signed-JWT verifier from the flags, or
// returns nil when JWT identity is disabled (any of issuer/audience/jwks unset). A
// build failure — a bad config, a non-https JWKS URL, or an unreachable JWKS — is
// fatal so identity never silently no-ops (jwtauth.New fetches the JWKS up front
// and errors if it can't). The one verifier is reused by both the principal
// resolver and the webhook receiver, so the JWKS is fetched once.
//
// coverage-ignore-func: startup wiring — exercised via jwtauth's own tests.
// coverage-ignore-start: main-or-wiring: startup wiring; jwtauth.New fetches a real JWKS over HTTPS at boot and this
// fails startup on an error —
// verifier construction is covered by jwtauth's own tests
func buildIdentityVerifier(ctx context.Context, f *serverFlags) (*jwtauth.Verifier, error) {
	if f.jwtIssuer == "" || f.jwtAudience == "" || f.jwtJWKSURL == "" {
		return nil, nil //nolint:nilnil // JWT identity is off: no verifier, and not an error
	}
	v, err := jwtauth.New(ctx, jwtauth.Config{
		Issuer:   f.jwtIssuer,
		Audience: f.jwtAudience,
		JWKSURL:  f.jwtJWKSURL,
	})
	if err != nil {
		return nil, fmt.Errorf("jwt identity: failed to initialize verifier: %w", err)
	}
	slog.Info("jwt identity enabled", "issuer", f.jwtIssuer, "header", f.jwtHeader)
	return v, nil
}

// coverage-ignore-end

// buildWebhookVerifier returns the verifier for POST /webhooks/idp when
// -webhook-audience and -webhook-action are both set, and nil when neither is.
// It requires JWT identity (the webhook reuses that verifier's JWKS/issuer); a
// webhook audience without JWT identity, or a build failure, is an error so a
// misconfiguration fails loud rather than silently leaving the endpoint off.
//
// Built once per process: the verifier holds the replay set, which a rebuilt
// app must share.
//
// coverage-ignore-func: startup wiring — exercised via the shim + verifier tests.
// coverage-ignore-start: main-or-wiring: startup wiring; the enable path builds a real webhook
// verifier, reachable only at process start
func buildWebhookVerifier(f *serverFlags, idv *jwtauth.Verifier) (*jwtauth.WebhookVerifier, error) {
	if f.webhookAudience == "" && f.webhookAction == "" {
		return nil, nil //nolint:nilnil // disabled is not an error
	}
	if f.webhookAudience == "" || f.webhookAction == "" {
		return nil, errors.New("webhook: both -webhook-audience and -webhook-action are required to enable POST /webhooks/idp")
	}
	if idv == nil {
		return nil, errors.New("webhook: -webhook-* requires JWT identity " +
			"(-jwt-issuer/-jwt-audience/-jwt-jwks-url); the webhook reuses that JWKS")
	}
	wv, err := jwtauth.NewWebhookVerifier(idv, f.webhookAudience)
	if err != nil {
		return nil, fmt.Errorf("webhook: initialize verifier: %w", err)
	}
	slog.Info("idp webhook enabled", "audience", f.webhookAudience, "action", f.webhookAction)
	return wv, nil
}

// assertionVerifierAdapter bridges the concrete jwtauth.Verifier to the
// httpapi JWT gate's expected shape, translating jwtauth.AssertionClaims into
// httpapi.AssertedIdentity. Like webhookVerifierAdapter it lives in the wiring
// layer — the one place allowed to import both packages — so httpapi needn't
// depend on jwtauth (the inward-pointing layering rule).
//
// The gate consumes VerifyAssertion (not VerifySubject) so the assertion's
// org/roles reach the Principal it stamps; a subject-only adapter here would
// silently strip every asserted role (TKT-OJL2GN).
//
// The same applies to principal_type/scope (TKT-IAC8TX), with the failure
// running the other way: dropping a role removes access, dropping a
// principal_type removes the CEILING and hands a restricted client its acting
// user's full grants. Every claim this adapter forgets is a silent widening.
type assertionVerifierAdapter struct{ v *jwtauth.Verifier }

func (a assertionVerifierAdapter) VerifyAssertion(
	ctx context.Context, raw string,
) (httpapi.AssertedIdentity, error) {
	c, err := a.v.VerifyAssertion(ctx, raw)
	if err != nil {
		return httpapi.AssertedIdentity{}, err
	}
	return assertedIdentity(c), nil
}

// coverage-ignore-end

// assertedIdentity copies every verified claim into the gate's shape. It is
// split from the adapter so a test can check that no field is forgotten
// without a live JWKS.
func assertedIdentity(c jwtauth.AssertionClaims) httpapi.AssertedIdentity {
	return httpapi.AssertedIdentity{
		Subject:       c.Subject,
		OrgID:         c.OrgID,
		OrgSlug:       c.OrgSlug,
		OrgName:       c.OrgName,
		Roles:         c.Roles,
		PrincipalType: c.PrincipalType,
		Scopes:        c.Scopes,
		Email:         c.Email,
		ExpiresAt:     c.ExpiresAt,
	}
}

// webhookVerifierAdapter bridges the concrete jwtauth.WebhookVerifier to the
// httpapi receiver's expected shape, translating jwtauth.WebhookClaims into
// httpapi.WebhookClaims. This adapter lives in the wiring layer — the one place
// allowed to import both packages — so httpapi needn't depend on jwtauth (the
// inward-pointing layering rule, mirroring the JWTPrincipalResolver seam).
type webhookVerifierAdapter struct{ v *jwtauth.WebhookVerifier }

func (a webhookVerifierAdapter) VerifyWebhook(ctx context.Context, raw string) (httpapi.WebhookClaims, error) {
	c, err := a.v.VerifyWebhook(ctx, raw)
	if err != nil {
		return httpapi.WebhookClaims{}, err
	}
	return httpapi.WebhookClaims{Event: c.Event, UserID: c.UserID, OrgID: c.OrgID, ID: c.ID}, nil
}

// Main runs rela-server with args in the shape of [os.Args] and returns the
// process exit code. args[1] == "tenant" runs the tenant admin command;
// anywhere else "tenant" is a stray argument. Exit codes: 0 after a clean shutdown or -h, 1 when startup or
// serving fails, 2 for a usage error or a refused option. It serves until
// ctx ends or a SIGINT or SIGTERM arrives, then shuts down gracefully.
//
// coverage-ignore-func: process entry point
// coverage-ignore-start: main-or-wiring: process entry point — discovers services, builds the app, binds a listener,
// and calls ListenAndServe;
// every branch is startup wiring or an exit code
func Main(ctx context.Context, args []string, opts ...Option) int {
	ui, err := newUIOptions(opts)
	if err != nil {
		fmt.Fprintln(os.Stderr, "rela-server:", err)
		return 2
	}
	if len(args) == 0 {
		args = []string{"rela-server"}
	}
	if len(args) > 1 && args[1] == tenantCommand {
		configureLogging(false, false)
		return runTenant(ctx, args[2:], productionTenantIO())
	}
	f, code := parseFlags(args)
	if f == nil {
		return code
	}
	f.ui = ui
	configureLogging(f.verbose, f.quiet)
	if err = principal.RefuseRunAsEnv(os.LookupEnv); err != nil {
		slog.Error("refusing to start", "error", err)
		return 1
	}
	accessLog, err := openAccessLog(f.accessLog)
	if err != nil {
		fmt.Fprintln(os.Stderr, "rela-server:", err)
		return 1
	}
	if ui.ui == nil {
		slog.Info("no web UI: serving the API and MCP only")
	}

	// Record the command-confinement decision BEFORE building any services: the
	// choice is read by every cmdexec.Runner at construction, and appbuild.Discover
	// may build one. Applying it after discovery would confine (or fail closed on)
	// a host the operator explicitly opted out of. Keep this above discoverProject.
	applyCommandConfinement(f.unconfinedCommand, f.sandboxReadPaths)

	// -tenant-mode (or RELA_TENANT_MODE=1) turns tenant mode on; without it
	// the server runs one store, and refuses a tenant deployment.
	if err = refuseTenantOnlyFlags(f.tenant); err != nil {
		slog.Error("refusing to start", "error", err)
		return 1
	}
	if f.tenant.enabled {
		return runTenantMode(ctx, f, accessLog)
	}
	if err = refuseTenantDeployment(ctx, f.projectDir, os.Getenv); err != nil {
		slog.Error("refusing to start", "error", err)
		return 1
	}

	svc, err := discoverProject(f) //nolint:contextcheck // discovery takes no ctx; it reads local files only
	if err != nil {
		slog.Error("failed to initialize project services", "error", err)
		return 1
	}
	if f.readOnly {
		slog.Warn("rela-server is read-only; every write request will be refused")
	}

	srv, err := newServer(ctx, f, svc, accessLog)
	if err != nil {
		reportInitError(err)
		return 1
	}
	httpSrv := newHTTPServer(srv.addr, srv)

	warnExposedBind(f, svc)
	if err = startPprofIfRequested(f.debugPprof); err != nil {
		slog.Error("pprof startup failed", "error", err)
		return 1
	}

	slog.Info("starting server", "name", srv.cur.Load().app.Cfg().App.Name, "addr", "http://"+srv.addr)
	serveErr := serveUntilSignal(ctx, httpSrv)
	// http.Server.Shutdown leaves hijacked connections open; the co-editing
	// relay holds those.
	shutdownCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), shutdownGrace)
	if cerr := srv.collab.Shutdown(shutdownCtx); cerr != nil {
		slog.Warn("closing co-editing connections", "error", cerr)
	}
	cancel()
	srv.close(closeLimit)
	if serveErr != nil {
		slog.Error("server stopped", "error", serveErr)
		return 1
	}
	return 0
}

// shutdownGrace bounds how long a graceful shutdown waits for in-flight
// requests to finish before the process exits.
const shutdownGrace = 5 * time.Second

// serveUntilSignal runs srv until it fails or a SIGINT/SIGTERM arrives, then
// shuts it down gracefully. Graceful shutdown drains in-flight requests, and is
// REQUIRED for coverage-instrumented builds: Go's `-cover` runtime only writes
// counter data on a clean process exit, so a bare SIGTERM that killed the
// process mid-serve would discard all coverage gathered during e2e runs.
// Returning an error (rather than calling os.Exit here) keeps the deferred
// cancel reachable.
func serveUntilSignal(ctx context.Context, srv *http.Server) error {
	serveErr := make(chan error, 1)
	go func() {
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			serveErr <- err
		}
	}()

	sig := make(chan os.Signal, 1)
	signal.Notify(sig, syscall.SIGINT, syscall.SIGTERM)
	defer signal.Stop(sig)
	select {
	case err := <-serveErr:
		return err
	case s := <-sig:
		slog.Info("shutting down", "signal", s.String())
	case <-ctx.Done():
		slog.Info("shutting down", "reason", context.Cause(ctx).Error())
	}
	return shutDown(context.WithoutCancel(ctx), srv, shutdownGrace)
}

// coverage-ignore-end

// shutDown stops srv and gives running requests grace to finish. It then
// cancels the rest, so that none keeps a database connection that closing
// the services waits for.
func shutDown(ctx context.Context, srv *http.Server, grace time.Duration) error {
	ctx, cancel := context.WithTimeout(ctx, grace)
	defer cancel()
	err := srv.Shutdown(ctx)
	if err != nil {
		_ = srv.Close()
	}
	return err
}

// newHTTPServer serves the data-entry handler with cleartext HTTP/2
// alongside HTTP/1.1. Go's http.Server only negotiates HTTP/2 automatically
// when serving TLS, so for plaintext we opt in via Protocols.SetUnencryptedHTTP2.
// This matters because the data-entry SPA holds a permanent EventSource to
// /api/v1/_events — under HTTP/1.1 that eats one of the browser's per-host
// connection slots (Firefox default 6), and under concurrent navigation the
// pool runs dry. HTTP/2 multiplexes many streams over a single connection
// so the per-host limit becomes irrelevant. The opt-in is transparent to
// HTTP/1.1 clients (curl without --http2) and to all existing middlewares —
// they still see a normal *http.Request with Host/Origin/etc. populated the
// same way.
//
// coverage-ignore-func: server construction, exercised via integration tests
func newHTTPServer(addr string, handler http.Handler) *http.Server {
	protocols := &http.Protocols{}
	protocols.SetHTTP1(true)
	protocols.SetUnencryptedHTTP2(true)
	return &http.Server{
		Addr:              addr,
		Handler:           handler,
		Protocols:         protocols,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		// WriteTimeout intentionally 0: SSE and command-exec stream
		// long-lived responses and would otherwise be killed mid-flight.
		// Trade-off: a slow-reading client can hold a goroutine open as
		// long as it accepts data slowly. On a loopback bind that risk
		// is limited to local processes; see docs/server-security.md for the
		// residual exposure when --bind opts into LAN access.
		WriteTimeout: 0,
		IdleTimeout:  120 * time.Second,
	}
}

// commandAuthorizer aliases the authorizer the httpapi package hands back.
// The interface itself is unexported there (it is an httpapi-internal seam),
// so this alias is how main names the value it threads into NewApp.
type commandAuthorizer = interface {
	Authorize(ctx context.Context, cmd httpapi.CommandConfig) bool
}

// buildCommandAuthorizer picks the command-exec authorizer once, from the
// configured ACL plus the bind and the explicit override. Fails rather than
// degrading: a server that cannot decide how to gate shell execution must not
// start and quietly pick a default.
func buildCommandAuthorizer(f *serverFlags, svc *appbuild.Services) (commandAuthorizer, error) {
	// Tenant mode turns commands off: they run with sh -c in the one
	// project root every tenant shares (TKT-3RWQ1PK).
	if f.tenant.enabled {
		return httpapi.TenantModeCommandAuthorizer(), nil
	}
	authz, err := httpapi.SelectCommandAuthorizer(
		svc.ACL(), svc.ACLDeclarative(),
		httpapi.CommandBind{Loopback: isLoopbackHost(f.bind), AllowUnauthenticated: f.allowUnauthCommands},
		httpapi.CommandAuthNotifier{
			OnOverride: func() { warnUnauthenticatedCommands(f.bind) },
			OnRefuse:   func() { warnCommandsRefused(f.bind) },
		})
	if err != nil {
		return nil, fmt.Errorf("select command authorizer: %w", err)
	}
	return authz, nil
}

// warnUnauthenticatedCommands is invoked by SelectCommandAuthorizer when the
// --allow-unauthenticated-commands override actually takes effect on a
// non-loopback bind, so the hazard shows up in every boot log.
//
// coverage-ignore: startup log side effect.
func warnUnauthenticatedCommands(bind string) {
	slog.Warn("commands run WITHOUT access control on this non-loopback bind: "+
		"--allow-unauthenticated-commands is set and there is no acl.yaml. "+
		"Any client reaching this server can execute configured shell commands. "+
		"See docs/server-security.md.",
		"bind", bind)
}

// warnCommandsRefused explains a refusal at startup instead of letting the
// operator discover it as vanished buttons and a bare 403 with nothing in the
// log. Symmetric with warnUnauthenticatedCommands: the override is loud because
// it opens a network shell, and the refusal is loud because it changes the
// behavior of a deployment that used to work.
//
// It fires whenever the refusing authorizer is selected, without consulting the
// command list: the authorizer is chosen before the config is loaded, and a
// project with no commands: entries is only told that a surface it does not use
// is closed.
func warnCommandsRefused(bind string) {
	slog.Warn("configured commands are REFUSED on this non-loopback bind: "+
		"there is no acl.yaml and --allow-unauthenticated-commands is not set. "+
		"Add an acl.yaml and give each command a permission:, or pass "+
		"--allow-unauthenticated-commands if this deployment is isolated another way. "+
		"See docs/server-security.md.",
		"bind", bind)
}

// shouldWarnNoACL reports whether the operator should be told they
// are running with no access control on a non-loopback bind.
//
// True iff:
//   - The active ACL is [acl.NopACL] (i.e. no `acl.yaml`, and the
//     operator didn't pass `--read-only`).
//   - `--read-only` is NOT set (read-only is a stronger guarantee
//     than `acl.yaml` — no need to nag).
//
// Extracted so the warning logic is unit-testable without spinning
// up a server.
func shouldWarnNoACL(active acl.ACL, readOnly bool) bool {
	if readOnly {
		return false
	}
	_, isNop := active.(acl.NopACL)
	return isNop
}

// configureLogging sets the default slog logger based on verbose/quiet flags.
func configureLogging(verbose, quiet bool) {
	level := slog.LevelInfo
	switch {
	case verbose:
		level = slog.LevelDebug
	case quiet:
		level = slog.LevelWarn
	}
	handler := slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: level})
	slog.SetDefault(slog.New(handler))
}

// startPprofIfRequested launches a diagnostic net/http/pprof listener on
// a separate loopback-only port if addr is non-empty. Returns nil and
// does nothing if addr is empty (the default; pprof off).
//
// pprof handlers are registered on a private mux rather than via the
// usual `_ "net/http/pprof"` blank import, which would register on
// http.DefaultServeMux and risk leaking the diagnostic surface if any
// other code in the process accidentally serves DefaultServeMux. The
// listener also refuses non-loopback binds so a misconfigured
// --bind 0.0.0.0 cannot accidentally expose goroutine dumps to the LAN.
//
// coverage-ignore-func: diagnostic-only, off by default
func startPprofIfRequested(addr string) error {
	if addr == "" {
		return nil
	}
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return fmt.Errorf("invalid --debug-pprof address %q: %w", addr, err)
	}
	if !isLoopbackHost(host) {
		return fmt.Errorf("--debug-pprof must bind to loopback (got %q)", host)
	}

	// Build our own mux with pprof handlers explicitly registered. The
	// stdlib net/http/pprof package exposes the handler functions
	// directly so we can wire them onto a private mux.
	// coverage-ignore-start: os-fs-event: launches a real net/http/pprof listener in a goroutine (diagnostic-only, off
	// by default); the pure
	// validation branches above are reachable and left as gaps
	mux := http.NewServeMux()
	mux.HandleFunc("/debug/pprof/", pprof.Index)
	mux.HandleFunc("/debug/pprof/cmdline", pprof.Cmdline)
	mux.HandleFunc("/debug/pprof/profile", pprof.Profile)
	mux.HandleFunc("/debug/pprof/symbol", pprof.Symbol)
	mux.HandleFunc("/debug/pprof/trace", pprof.Trace)

	srv := &http.Server{
		Addr:              addr,
		Handler:           mux,
		ReadHeaderTimeout: 5 * time.Second,
	}
	go func() {
		slog.Info("pprof listening", "addr", "http://"+addr+"/debug/pprof/")
		if err := srv.ListenAndServe(); err != nil {
			slog.Warn("pprof server stopped", "error", err)
		}
	}()
	return nil
	// coverage-ignore-end
}

// isLoopbackHost reports whether host is the loopback interface.
func isLoopbackHost(host string) bool {
	switch strings.ToLower(host) {
	case "localhost", "127.0.0.1", "::1":
		return true
	}
	if ip := net.ParseIP(host); ip != nil {
		return ip.IsLoopback()
	}
	return false
}

// nativeHalyardClients reports whether native Halyard clients, which send
// no Origin, may use the Halyard binding: only with the dataentry dev user
// set (every caller already acts as that user) and a loopback bind (only
// this machine reaches the server). Production setups have neither.
func nativeHalyardClients(bind, devUser string) bool {
	return strings.TrimSpace(devUser) != "" && isLoopbackHost(bind)
}

func closeServices(svc *appbuild.Services) {
	if err := svc.Close(); err != nil {
		slog.Warn("closing services", "error", err)
	}
}

// warnExposedBind logs the startup hazards of a bind beyond loopback.
func warnExposedBind(f *serverFlags, svc *appbuild.Services) {
	if isLoopbackHost(f.bind) {
		return
	}
	slog.Warn("rela-server bound beyond loopback; see docs/server-security.md for threat model",
		"bind", f.bind)
	if f.principalHeader != "" {
		// The combination — exposed bind + header-trusted principal —
		// is exactly the deployment the security doc warns against.
		// Log a second time so an operator scanning startup output
		// sees the explicit hazard, not just the generic bind warning.
		slog.Warn("--principal-header set on non-loopback bind: "+
			"audit attribution trusts an HTTP header from the network; "+
			"only safe if a reverse proxy strips + replaces the header. "+
			"See docs/server-security.md.",
			"bind", f.bind, "header", f.principalHeader)
	}
	if strings.TrimSpace(os.Getenv(httpapi.EnvDataEntryUserVar)) != "" {
		// The 401 unauthenticated hint offers the env var for local
		// use (TKT-QR1VTP). Beyond loopback it makes every caller that
		// one user, so say so here too.
		slog.Warn("$"+httpapi.EnvDataEntryUserVar+" set on non-loopback bind: "+
			"every client that reaches this server acts as that user. "+
			"Use --jwt-* instead. See docs/server-security.md.",
			"bind", f.bind)
	}
	if shouldWarnNoACL(svc.ACL(), f.readOnly) {
		// Non-loopback bind without `acl.yaml` and without
		// `--read-only` means anyone reaching this server can write.
		// The Origin / Host hardening from FEAT-ESLP still blocks
		// browser-driven cross-origin writes, but a direct API call
		// from inside the network is unauthenticated by design.
		// Operators serving multi-user need either `acl.yaml` or a
		// reverse proxy that enforces access; the warning surfaces
		// the gap at startup rather than at first-incident time.
		slog.Warn("rela-server bound beyond loopback without acl.yaml: "+
			"every reachable client can write. Add an acl.yaml at the project "+
			"root or pass --read-only. See docs/server-security.md.",
			"bind", f.bind)
	}
}

// reportInitError prints a configuration validation failure as a list, and
// logs any other startup error.
func reportInitError(err error) {
	var configErr *httpapi.ConfigValidationError
	if errors.As(err, &configErr) {
		fmt.Fprintln(os.Stderr, "Configuration validation failed:")
		for _, e := range configErr.Errors {
			fmt.Fprintf(os.Stderr, "  - %s\n", e)
		}
		return
	}
	slog.Error("failed to initialize", "error", err)
}

// registerCommandFlags registers the external-command confinement flags.
func registerCommandFlags(flag *goflag.FlagSet, f *serverFlags) {
	flag.BoolVar(&f.unconfinedCommand, "unconfined-commands", os.Getenv(cmdexec.EnvUnconfinedCommands) == "1",
		"Run external scan/transform/export commands UNCONFINED (no sandbox). "+
			"Only for hosts that cannot sandbox (no bubblewrap / a kernel without "+
			"unprivileged user namespaces / a locked-down container) or that isolate "+
			"at another layer. Without this, such a host refuses to run those "+
			"commands. Accepts running third-party parsers on untrusted input "+
			"unconfined — see docs/transforms.md. Also enabled by "+
			"RELA_UNCONFINED_COMMANDS=1.")
	f.sandboxReadPaths = map[cmdexec.Purpose]*string{
		cmdexec.PurposeTransform: flag.String("sandbox-transform-read-paths",
			os.Getenv(cmdexec.EnvSandboxTransformReadPaths),
			"Host paths that sandboxed transform commands (export transforms, attachment "+
				"transform steps, document commands) may read, separated by ':' like PATH. "+
				"Commands always get the binary and library directories (/usr, /bin, /sbin, "+
				"/lib*); anything else a converter needs (e.g. /etc/paperspecs and "+
				"/var/lib/texmf for xelatex) must be listed here. These commands parse "+
				"untrusted content: listed files are readable and unix sockets connectable, "+
				"so list single files, never a daemon socket. Defaults to "+
				"$"+cmdexec.EnvSandboxTransformReadPaths+". See docs/transforms.md."),
		cmdexec.PurposeScan: flag.String("sandbox-scan-read-paths",
			os.Getenv(cmdexec.EnvSandboxScanReadPaths),
			"Host paths that sandboxed attachment scan commands may read, separated by "+
				"':' like PATH, on top of /usr, /bin, /sbin and /lib*. For clamdscan: the "+
				"clamd socket file and clamd.conf. List the socket file, never /run or "+
				"/var/run. Defaults to $"+cmdexec.EnvSandboxScanReadPaths+
				". See docs/attachment-security.md."),
	}
}
