package httpapi

import (
	"encoding/json"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

// SecurityConfig configures the HTTP security middlewares.
//
// rela-server is intended to run on a local port, but a browser visiting any
// other site is already inside the loopback trust boundary. These middlewares
// reject:
//
//   - Requests whose Host header is not in the loopback allowlist
//     (DNS rebinding defense).
//   - Requests to sensitive endpoints whose Origin (or Referer fallback) is
//     not in the allowlist (CSRF / cross-origin read defense).
//
// All sensitive endpoints are protected on every method, not just non-safe
// ones, because some handlers (e.g. /api/command/) historically accept GET
// for state-changing operations and a method-based filter would miss
// `<img src=...>` style attacks.
type SecurityConfig struct {
	// BindAddress is the host:port (or :port) the server is bound to.
	// Used to derive the default Host and Origin allowlists.
	BindAddress string
	// AllowedOrigins are extra origins permitted in addition to the
	// loopback defaults derived from BindAddress. Used to allow dev servers
	// such as Vite running on a different port.
	AllowedOrigins []string
	// NativeHalyardClients lets a request to the Halyard binding
	// ([HalyardPath]) that carries no browser signal skip the same-origin
	// check, so native Halyard clients (the terminal client, the Swift app)
	// can use a local dev or demo server. The server sets it only in the
	// dataentry dev-user mode on a loopback bind; see
	// [security.allowNativeHalyard] for the threat model.
	NativeHalyardClients bool
}

// security is the runtime state computed from a SecurityConfig.
type security struct {
	// allowedHosts is the set of acceptable Host header values, lowercased.
	// Empty (nil or zero-length) means "accept any Host" — only used when
	// the operator binds to an unspecified address (0.0.0.0 / ::), where
	// the legitimate Host depends on which interface and DNS name the
	// client used and cannot be enumerated ahead of time.
	allowedHosts map[string]struct{}
	// allowedOrigins is the set of acceptable Origin/Referer values for
	// sensitive paths, normalized via normaliseOrigin.
	allowedOrigins map[string]struct{}
	// nativeHalyard is SecurityConfig.NativeHalyardClients.
	nativeHalyard bool
}

// newSecurity prepares the host and origin allowlists from cfg.
func newSecurity(cfg SecurityConfig) (*security, error) {
	host, port, err := splitBindAddress(cfg.BindAddress)
	if err != nil {
		return nil, err
	}

	allowedHosts := make(map[string]struct{})
	addHost := func(h string) {
		allowedHosts[strings.ToLower(h)] = struct{}{}
	}

	allowedOrigins := make(map[string]struct{})
	addOrigin := func(o string) {
		allowedOrigins[o] = struct{}{}
	}

	switch {
	case isUnspecified(host):
		allowedHosts = nil

	case isLoopback(host):
		addHost(net.JoinHostPort("127.0.0.1", port))
		addHost(net.JoinHostPort("localhost", port))
		addHost(net.JoinHostPort("::1", port))
		addOrigin("http://" + net.JoinHostPort("127.0.0.1", port))
		addOrigin("http://" + net.JoinHostPort("localhost", port))
		addOrigin("http://" + net.JoinHostPort("::1", port))

	default:
		addHost(net.JoinHostPort(host, port))
		addOrigin("http://" + net.JoinHostPort(host, port))
	}

	for _, raw := range cfg.AllowedOrigins {
		o, parseErr := normaliseOrigin(raw)
		if parseErr != nil {
			return nil, parseErr
		}
		addOrigin(o)
	}

	return &security{
		allowedHosts:   allowedHosts,
		allowedOrigins: allowedOrigins,
		nativeHalyard:  cfg.NativeHalyardClients,
	}, nil
}

// requireLocalHost rejects requests whose Host header is not in the allowlist.
// This defends against DNS rebinding: even after the attacker rebinds their
// hostname to 127.0.0.1, the browser still sends Host: attacker.example.
//
// When allowedHosts is nil (operator bound to an unspecified address) the
// check is bypassed entirely. The Origin allowlist remains in force and is
// the only CSRF gate in that mode.
func (s *security) requireLocalHost(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if s.allowedHosts != nil {
			if _, ok := s.allowedHosts[strings.ToLower(r.Host)]; !ok {
				s.reject(w, r, "host_not_allowed")
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

// AllowFullScriptDetail reports whether the caller of r should receive the
// rich script-error envelope (source slice, full stack, captured print()
// output). Returns true only for loopback peers. Behind a reverse proxy
// this fails closed (the proxy IP is non-loopback) — the right default
// since the data-entry server has no auth layer; rich envelopes would
// otherwise leak script source and captured print() output across the
// LAN. Intentionally does not honor X-Forwarded-For; any future
// proxy-aware middleware must keep this gate honest.
func (s *security) AllowFullScriptDetail(r *http.Request) bool {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	return isLoopback(host)
}

// requireSameOrigin rejects sensitive requests whose Origin (or Referer fallback)
// is not in the allowlist. Applies to every HTTP method on the configured
// sensitive paths, because some endpoints (notably /api/command/) accept GET
// and a method-based filter would miss `<img src=...>` style attacks.
func (s *security) requireSameOrigin(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !isSensitivePath(r.URL.Path) {
			next.ServeHTTP(w, r)
			return
		}

		if isCSRFExempt(r) || s.allowNativeHalyard(r) {
			next.ServeHTTP(w, r)
			return
		}

		origin, ok := requestOrigin(r)
		if !ok {
			s.reject(w, r, "origin_missing")
			return
		}
		if _, allowed := s.allowedOrigins[origin]; !allowed {
			s.reject(w, r, "origin_not_allowed")
			return
		}
		next.ServeHTTP(w, r)
	})
}

// HalyardPath is the path of the Halyard binding of rela-halyard
// (halyardui.Prefix). httpapi cannot import halyardui, so the literal is
// repeated here; a test in halyardui checks that the two agree.
const HalyardPath = "/api/halyard"

// allowNativeHalyard reports whether r is a native Halyard client's request
// that may skip the same-origin check: the server runs with
// NativeHalyardClients, the path is the Halyard binding, and the request
// carries no browser signal (no Sec-Fetch-Site, Cookie, Origin or Referer).
//
// Threat model. The same-origin check stops cross-site request forgery: a
// page on another site that makes the user's browser send a request that
// rides the user's credentials. Such a request always comes from a browser,
// and a browser always marks it: it sends Sec-Fetch-Site (which a script
// cannot set or remove), sends Origin on every cross-origin POST and on
// every request that is not a simple GET, and sends the site's cookies. A
// request without any of those is not a browser request, so the check
// protects nothing there; a non-browser client can set any header it likes
// anyway. A present Origin or Referer, including one from a foreign site,
// keeps the full check.
//
// The relaxation is on only when the server already trusts every caller:
// in the dataentry dev-user mode ($RELA_DATAENTRY_USER) every request acts
// as that one user without credentials, and the server binds to loopback,
// so only processes on this machine reach it. Such a process could already
// call rela's script API (/api/v1) the same way. Production servers (JWT,
// a principal header, or any non-loopback bind) never set it, so their
// Halyard binding keeps the full same-origin check. The Host check
// (requireLocalHost) still runs, so DNS rebinding stays blocked.
func (s *security) allowNativeHalyard(r *http.Request) bool {
	if !s.nativeHalyard {
		return false
	}
	if r.URL.Path != HalyardPath && !strings.HasPrefix(r.URL.Path, HalyardPath+"/") {
		return false
	}
	return !hasBrowserSignal(r)
}

// reject writes a 403 response in a consistent format and logs the rejection.
//
// All header values are quoted via strconv.Quote so an attacker-controlled
// Origin/Referer/Host with embedded newlines cannot inject fake log lines
// into structured log destinations.
func (s *security) reject(w http.ResponseWriter, r *http.Request, reason string) {
	const maxLogFieldLen = 200
	origin := r.Header.Get("Origin")
	if origin == "" {
		origin = r.Header.Get("Referer")
	}
	slog.Warn("security blocked request",
		"rule", reason,
		"host", strconv.Quote(truncate(r.Host, maxLogFieldLen)),
		"origin", strconv.Quote(truncate(origin, maxLogFieldLen)),
		"path", strconv.Quote(truncate(shapedPath(r), maxLogFieldLen)),
	)

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusForbidden)
	_ = json.NewEncoder(w).Encode(map[string]string{
		"error":  "forbidden",
		"reason": reason,
	})
}

// sensitivePathPrefixes lists the path prefixes protected by requireSameOrigin.
//
// Read-only public endpoints (static assets, the SPA shell) are intentionally
// excluded — they have the lighter Host-only protection so a malicious page
// cannot infer that the server exists, but their content carries no project
// data and is safe to fetch cross-origin. Everything that reads or writes
// project state lives behind one of these prefixes.
var sensitivePathPrefixes = []string{
	"/api/", // covers /api/v1/* and all sub-paths including SSE
}

// nonBrowserExemptPrefixes are sensitive paths whose same-origin (CSRF) check is
// relaxed for requests that are provably NOT browser-credentialed — see
// [isCSRFExempt]. The Host check always still runs.
//
// Non-browser API clients (the CLI, curl, calendar pollers, scripts) legitimately
// send no Origin and would otherwise be rejected as `origin_missing`. We must
// NOT blanket-exempt a path: the app has no application-layer auth (identity is
// the proxy-set X-Forwarded-User), so if the fronting OAuth proxy authenticates
// the browser by SESSION COOKIE, a malicious page could cross-origin fetch() an
// exempt path with credentials and ride the victim's session — textbook CSRF.
// The Host check does not stop that (the attacker hits the real hostname). So
// the exemption is conditioned on the request carrying NO cookie and NO browser
// origin (see isCSRFExempt), which a CSRF request always carries and a
// non-browser client never does.
//
// WHY THE HEURISTIC IS NEEDED AT ALL — and when it retires.
// The deployment model fronts rela with an identity-aware reverse proxy that
// serves BOTH auth modes on this same path: a browser bearing the proxy's
// session COOKIE, and a non-browser client bearing `Authorization: Bearer`. Header-trust
// proxies like oauth2-proxy (the documented default), Authelia, Vouch, or a Traefik
// ForwardAuth all NORMALIZE both into the same X-Forwarded-User and forward no
// reliable "this was bearer vs cookie" signal, so the app cannot distinguish a
// non-browser client from a browser by what the proxy sets — it must infer it from the
// browser-attached signals in isCSRFExempt. The heuristic is therefore a direct
// consequence of the trust-the-forwarded-header model, not of any one proxy.
// It becomes removable when EITHER the operator strips inbound Cookie on this
// location at the proxy (structurally cookie-proof), OR rela validates a signed
// proxy assertion / Bearer token itself and REQUIRES it here, rejecting
// cookie-only requests (CSRF-immune by construction) — the FEAT-ESLP track. The
// latter is also what a signed-assertion proxy (Pomerium, Ory Oathkeeper,
// authentik) enables: rela verifies the identity instead of inferring it. Until
// one of those lands, this exemption + isCSRFExempt is load-bearing; do not
// remove it.
var nonBrowserExemptPrefixes = []string{
	// Calendar feeds (TKT-RDM9M5) are fetched by non-browser pollers (Apple
	// dataaccessd, Google's fetcher) that send no Cookie / Origin / Sec-Fetch-*.
	// The exemption is conditioned on isCSRFExempt (provably
	// non-browser), so a browser fetch() of a feed still hits the same-origin
	// check. Feed responses are read-only and ACL-scoped to the request principal.
	"/api/v1/_feeds/",
	// CalDAV (TKT-MF1CWZ). A calendar client is the same shape as the feed
	// poller above: no Cookie, no Origin, no Sec-Fetch-* — so isCSRFExempt's
	// provably-non-browser test still gates the exemption, and a browser
	// fetch() of a CalDAV path is still same-origin checked.
	//
	// This is NOT a weakening for CalDAV specifically: without it the
	// endpoint is unreachable by any real client, since every CalDAV request
	// would fail the same-origin check. Authentication is unaffected — the
	// JWT gate still applies, and the ACL still scopes every read.
	"/api/v1/_caldav/",
	// Remote MCP (TKT-BDG8U9). An MCP client is a non-browser HTTP client —
	// no Cookie, no Origin, no Sec-Fetch-* — so isCSRFExempt's
	// provably-non-browser test still gates the exemption, and a browser
	// fetch() of the MCP endpoint is still same-origin checked.
	//
	// **This exemption is only sound because the endpoint requires verified
	// JWT identity.** [App.SetRemoteMCP] refuses to enable MCP without a JWT
	// gate for exactly this reason: in header-identity mode the terminal
	// resolver yields `User: "unknown"` and nothing would authenticate the
	// caller, so exempting the path would publish an unauthenticated remote
	// write surface. Unlike the entries above — which ride an already-required
	// gate — this one CREATES the requirement it depends on. If that refusal
	// is ever relaxed, this exemption must be removed with it.
	//
	// Note the trailing slash is absent: the endpoint is the exact path
	// MCPPath, not a subtree. isCSRFExempt uses HasPrefix, so this also
	// covers any future `/api/v1/_mcp/...` sub-route.
	MCPPath,
	// Advisory leases (TKT-4YPG4Q): renew, release and the caller's lease
	// list. The claim lives on the data route /api/v1/{plural}/{id}/_lease
	// and is already exempt through isNonBrowserExemptV1Path; without this
	// entry a script or agent could claim a lease over HTTP but never renew
	// or release it. A CSRF here gains nothing: renew and release act only on
	// the lease named by the secret lease_id in the body, which a cross-site
	// page does not know, and the list returns only the caller's own leases,
	// which a cross-site page cannot read. isCSRFExempt still requires the
	// no-cookie, no-Origin, no-Sec-Fetch shape, so a cookie-bearing
	// cross-origin request keeps the same-origin check. No trailing slash, so
	// that GET /api/v1/_leases is covered too.
	leasesPath,
	// The atomic batch create (TKT-BO8CYG9). It writes what POST on the data
	// routes writes, which are exempt through isNonBrowserExemptV1Path, and
	// it is meant for scripts and agents. Like those routes, and unlike the
	// MCP entry above, it is exempt in every identity mode: it rides the
	// same write gates, and creates no requirement of its own. The same
	// no-cookie, no-Origin, no-Sec-Fetch shape is required, so a browser
	// request keeps the same-origin check. The match is a prefix, as for
	// every entry here; no route other than this one starts with it.
	batchPath,
	// Record appends and reversals (TKT-J7Q9C4K). Like the batch create they
	// are meant for scripts and agents, and every write rides the same owner
	// write gate as an entity update. The no-cookie, no-Origin,
	// no-Sec-Fetch shape is still required.
	recordsPath,
	// The reconcile read (TKT-VP02WHG). A peer is a script, not a browser.
	// It is a POST only because a request lists many ranges; it writes
	// nothing, and its answer is the caller's own read, which a cross-site
	// page cannot read back. The same no-cookie, no-Origin, no-Sec-Fetch
	// shape is required, so a browser request keeps the same-origin check.
	reconcilePath,
	// NOTE: the /api/v1 data + schema routes are also non-browser exempt, but
	// they can't be a static prefix ({plural} varies per type), so they're
	// matched by isNonBrowserExemptV1Path (folded into isCSRFExempt) rather
	// than listed here. Same conditioning applies. The whole-segment entries
	// are in nonBrowserExemptSegments.
}

// nonBrowserExemptSegments are exempt like nonBrowserExemptPrefixes, but match
// only the path itself or a sub-path, so `/api/v1/_me` does not also cover a
// later `/api/v1/_mentions`.
//
// They are what a script client needs besides the data routes (TKT-FGUNTSW).
// The reads are the event stream, the caller's account and the caller's
// inbox: each answers only the caller's own read, which a cross-site page
// cannot read back. Three are writes, each safe for the same reason the
// data-route writes are:
//   - POST /_action/{id} runs a detail or toolbar action through the same
//     permission gate as the SPA's call;
//   - PUT /_events/{conn}/subscriptions acts only on a connection the caller
//     owns (any other is the unknown-connection 404);
//   - POST /_me provisions the caller's own user stub, as the SPA's first
//     load does.
//
// Like the batch and records entries they are exempt in every identity mode.
// The no-cookie, no-Origin, no-Sec-Fetch shape is still required, so a
// browser request keeps the same-origin check.
var nonBrowserExemptSegments = []string{
	"/api/v1/_action",
	"/api/v1/_events",
	"/api/v1/_me",
	inboxPath,
}

// insensitivePathPrefixes carves exceptions OUT of the sensitive prefixes above.
//
// Custom-app files (`/api/v1/_apps/<id>/...`) must NOT be same-origin gated:
// they load into a sandboxed iframe via `src=` and as sub-resources (the app's
// own js/css/images, and the reserved _rela.js SDK), all of which the browser
// fetches with NO Origin (top-level iframe navigation) or a stripped/`null`
// one — requireSameOrigin would 403 them as `origin_missing` and the app would
// never load. This is safe: app files carry no project data (they ARE the app's
// own static assets — an attacker fetching them learns only the app's source,
// which is project config, not user data), and each response carries the
// locking path-scoped CSP. The actual data surface (`/api/v1/*` proper) stays
// gated, and the app's iframe cannot reach it (CSP connect-src 'none' → only
// the same-origin host page's MessageChannel bridge talks to the API).
var insensitivePathPrefixes = []string{
	"/api/v1/_apps/",
}

// isNonBrowserExemptV1Path reports whether an /api/v1 path is one a non-browser
// API client uses, so the non-browser CSRF relaxation applies. It matches
// /api/v1/_schema, /api/v1/_openapi.json and the data routes /api/v1/{plural},
// whose first segment does not start with '_'. Other underscore-prefixed
// surfaces are browser surfaces and keep the full same-origin gate. The
// exemption still requires the no-cookie, no-origin, no-Sec-Fetch shape.
func isNonBrowserExemptV1Path(path string) bool {
	const base = "/api/v1/"
	if !strings.HasPrefix(path, base) {
		return false
	}
	rest := path[len(base):]
	if rest == "" {
		return false
	}
	if rest == "_openapi.json" {
		return true
	}
	first, _, _ := strings.Cut(rest, "/")
	if first == "_schema" {
		return true
	}
	return first != "" && first[0] != '_'
}

func isSensitivePath(path string) bool {
	for _, p := range insensitivePathPrefixes {
		if strings.HasPrefix(path, p) {
			return false
		}
	}
	for _, p := range sensitivePathPrefixes {
		if strings.HasPrefix(path, p) {
			return true
		}
	}
	return false
}

// isCSRFExempt reports whether a sensitive-path request may skip the same-origin
// check because it is provably not browser-driven. A browser always sends
// Sec-Fetch-Site, which JavaScript cannot set, so its presence means not exempt.
// A Cookie or Origin/Referer also means not exempt, for browsers older than
// Fetch Metadata. A request is exempt only on a non-browser-exempt path with
// none of those headers, a shape only a non-browser client produces.
func isCSRFExempt(r *http.Request) bool {
	exemptPath := false
	for _, p := range nonBrowserExemptPrefixes {
		if strings.HasPrefix(r.URL.Path, p) {
			exemptPath = true
			break
		}
	}
	for _, p := range nonBrowserExemptSegments {
		if r.URL.Path == p || strings.HasPrefix(r.URL.Path, p+"/") {
			exemptPath = true
			break
		}
	}
	if !exemptPath && isNonBrowserExemptV1Path(r.URL.Path) {
		exemptPath = true
	}
	return exemptPath && !hasBrowserSignal(r)
}

// hasBrowserSignal reports whether r carries a header that a browser adds:
// Sec-Fetch-Site, a Cookie, an Origin or a Referer.
func hasBrowserSignal(r *http.Request) bool {
	return r.Header.Get("Sec-Fetch-Site") != "" || len(r.Cookies()) > 0 ||
		r.Header.Get("Origin") != "" || r.Header.Get("Referer") != ""
}

// requestOrigin returns the request's effective origin, normalised to
// lowercase scheme and host with default ports made explicit. The second
// return value is false if no origin could be determined or the value is
// the literal "null" sent by sandboxed iframes.
func requestOrigin(r *http.Request) (string, bool) {
	if origin := r.Header.Get("Origin"); origin != "" {
		if origin == "null" {
			return "", false
		}
		o, err := normaliseOrigin(origin)
		if err != nil {
			return "", false
		}
		return o, true
	}
	if referer := r.Header.Get("Referer"); referer != "" {
		o, err := originFromURL(referer)
		if err != nil {
			return "", false
		}
		return o, true
	}
	return "", false
}

// originFromURL parses a full URL (e.g. a Referer header) and returns its
// scheme://host:port origin, normalised the same way as normaliseOrigin.
func originFromURL(raw string) (string, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return "", err
	}
	if u.Scheme == "" || u.Host == "" {
		return "", errMalformedOrigin
	}
	scheme := strings.ToLower(u.Scheme)
	host := strings.ToLower(u.Hostname())
	port := u.Port()
	if port == "" {
		switch scheme {
		case "http":
			port = "80"
		case "https":
			port = "443"
		default:
			return "", errMalformedOrigin
		}
	}
	return scheme + "://" + net.JoinHostPort(host, port), nil
}

// normaliseOrigin parses a URL and returns scheme://host:port with the
// scheme and hostname lowercased and the default port (80 for http,
// 443 for https) made explicit. Anything with a path, query, or fragment
// (other than a single trailing "/") is rejected as malformed per RFC 6454.
func normaliseOrigin(raw string) (string, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return "", err
	}
	if u.Scheme == "" || u.Host == "" {
		return "", errMalformedOrigin
	}
	scheme := strings.ToLower(u.Scheme)
	host := strings.ToLower(u.Hostname())
	port := u.Port()
	if port == "" {
		switch scheme {
		case "http":
			port = "80"
		case "https":
			port = "443"
		default:
			return "", errMalformedOrigin
		}
	}
	if u.Path != "" && u.Path != "/" {
		return "", errMalformedOrigin
	}
	if u.RawQuery != "" || u.Fragment != "" {
		return "", errMalformedOrigin
	}
	return scheme + "://" + net.JoinHostPort(host, port), nil
}

// errMalformedOrigin is returned by normaliseOrigin for unparseable input.
// Defined as a sentinel so callers can distinguish from network parse errors.
var errMalformedOrigin = &originError{"malformed origin"}

type originError struct{ msg string }

func (e *originError) Error() string { return e.msg }

// splitBindAddress accepts ":8080", "127.0.0.1:8080", or "[::1]:8080".
//
// An empty host (":port") means "listen on all interfaces" — same as
// "0.0.0.0:port" — and we preserve that intent so the caller can detect
// the unspecified address case via isUnspecified.
func splitBindAddress(addr string) (host, port string, err error) {
	if after, ok := strings.CutPrefix(addr, ":"); ok {
		return "0.0.0.0", after, nil
	}
	host, port, err = net.SplitHostPort(addr)
	if err != nil {
		return "", "", err
	}
	if host == "" {
		host = "0.0.0.0"
	}
	return host, port, nil
}

// isLoopback reports whether the given host is a loopback name or IP.
func isLoopback(host string) bool {
	switch strings.ToLower(host) {
	case "localhost", "127.0.0.1", "::1":
		return true
	}
	if ip := net.ParseIP(host); ip != nil {
		return ip.IsLoopback()
	}
	return false
}

// isUnspecified reports whether host is the IPv4 or IPv6 unspecified address
// (the "any" interface). When the server is bound to one of these, the Host
// allowlist must be relaxed because the legitimate Host depends entirely on
// how clients address the machine.
func isUnspecified(host string) bool {
	if host == "" {
		return true
	}
	if ip := net.ParseIP(host); ip != nil {
		return ip.IsUnspecified()
	}
	return false
}

// truncate returns s truncated to at most n runes, with "…" appended if cut.
// Rune-aware so multibyte UTF-8 strings are not sliced mid-codepoint.
func truncate(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "…"
}

// isSafePathSegment reports whether s is safe to embed in a filesystem path
// component. It allows ASCII alphanumerics, hyphen, underscore, and dot but
// rejects path separators, leading dot, `..`, NUL, control characters, and
// the empty string. Use it to validate path segments taken from URLs before
// they are joined into filenames.
func isSafePathSegment(s string) bool {
	if s == "" || s == "." || s == ".." {
		return false
	}
	if strings.HasPrefix(s, ".") {
		return false
	}
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z':
		case r >= 'A' && r <= 'Z':
		case r >= '0' && r <= '9':
		case r == '-' || r == '_' || r == '.':
		default:
			return false
		}
	}
	return true
}
