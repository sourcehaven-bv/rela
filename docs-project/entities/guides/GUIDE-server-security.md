---
id: GUIDE-server-security
type: guide
title: "Security model for rela-server"
status: published
order: 19
audience: advanced
summary: "Threat model, HTTP defenses, audit attribution, and residual risks for the rela-server data-entry app; how its read-side ACL coverage stands today."
---

`rela-server` is the HTTP data-entry app shipped with rela. It is intended to
run on a local port (`http://localhost:8080` by default) and be opened in your
normal browser.

This guide documents the threat model the server is hardened against, the
defenses it employs, the residual risks, and the configuration knobs available
to operators and developers. For the ACL system itself — the resolver
vocabulary, role configuration, and the read-side filtering guarantees — read
[GUIDE-acl-overview] and [GUIDE-acl-security]; this guide summarizes how that
coverage stands and links out rather than restating it.

## Threat model

The server runs on your machine, but your machine is not a closed system: any
website you visit can execute arbitrary JavaScript in a browser tab, and that
JavaScript can issue HTTP requests to `http://localhost:<port>` just like the
data-entry SPA does. Without active defenses, a malicious page could:

- Read live project events from the SSE endpoint (file changes, entity
  updates, git status).
- Create / update / delete entities in your project via cross-origin
  `fetch` requests.
- Trigger any configured shell command via `/api/command/`.
- Pivot via DNS rebinding to bypass loopback assumptions.

The threat model assumes:

- The attacker is a website loaded in your browser, executing JavaScript.
- The attacker can also use simple HTML primitives (`<img src=…>`,
  `<form>` POST) that bypass JavaScript-only defenses.
- The attacker controls DNS for hostnames they own (DNS rebinding).
- The attacker does **not** have local code execution on your machine.
  Local malware running with user privileges is out of scope; any program
  running as the current user can already do everything `rela-server` can.

## Defenses

`rela-server` enforces the following on every HTTP request:

### 1. Loopback binding by default

The server binds to `127.0.0.1` by default. Other machines on your LAN
cannot reach the server unless you explicitly opt in with `--bind`.

```sh
# Default: only this machine can reach it
rela-server

# Opt in to LAN access (review threat model first!)
rela-server --bind 0.0.0.0 --allowed-origin http://my-laptop.local:8080
```

When the bind address is non-loopback, the server prints a prominent warning
at startup. **You must also pass `--allowed-origin` for every hostname your
clients will use to reach the server**, otherwise their requests will be
rejected by the Origin allowlist (see §3 below). Common examples:

- `--allowed-origin http://192.168.1.5:8080` (LAN IP)
- `--allowed-origin http://my-laptop.local:8080` (mDNS / Bonjour)
- `--allowed-origin https://rela.example.com` (behind a reverse proxy with TLS)

When bound to `0.0.0.0` or `::` the **Host header check is disabled** (we
cannot enumerate the legitimate Host values ahead of time). The Origin
allowlist becomes the only CSRF gate in that mode, so make sure your
`--allowed-origin` set is accurate.

### 2. Host header allowlist (DNS rebinding defense)

Every request must carry a `Host` header matching the bound address (or one
of the loopback aliases when bound to loopback). Requests with spoofed Host
headers — the hallmark of a DNS rebinding attack — are rejected with `403`.

### 3. Origin allowlist on sensitive endpoints

Every browser request to `/api/...` must carry an `Origin` header (or
`Referer` fallback) matching the server's own origin. Requests from other
origins are rejected with `403`. A non-browser client on a set of exempt
paths may omit these headers; see
[Calling the API from curl, scripts, or non-browser clients](#calling-the-api-from-curl-scripts-or-non-browser-clients)
for the list.

The check applies on **every** HTTP method, including `GET`. This is
important: some endpoints (notably `/api/command/...`) are state-changing
even on `GET`, and a method-based filter would let `<img src=...>` style
attacks through.

Static assets (`/static/`, the SPA shell) are exempt — they leak no project
data and need to remain fetchable cross-origin in some setups.

### 4. SSE endpoints are same-origin for browsers

`/api/events` and `/api/v1/_events` no longer reflect the request `Origin`
back as `Access-Control-Allow-Origin` (which previously let any website
subscribe to your live project events). A browser request to either path
must pass the same Origin allowlist as the rest of `/api`.

`/api/v1/_events` also admits a non-browser client that sends no `Origin`,
no `Referer`, no cookie and no `Sec-Fetch-Site` header. See
[Calling the API from curl, scripts, or non-browser clients](#calling-the-api-from-curl-scripts-or-non-browser-clients)
for the full list of exempt paths.

### 5. Command output is downloaded by token, not by path

A command that reports an output file does not hand the browser a path, and
`/api/command-file/` does not accept one. The server keeps the file's
resolved path in memory under an opaque, unguessable token and the client may
only present that token.

The path is cleaned, made absolute, and resolved through any symlinks when the
token is minted; anything outside the project root, or containing a NUL byte,
never gets a token at all.

Presenting a valid token is not sufficient. Every download re-runs the same
authorization check that command execution runs, against the **current**
policy — so a token stops working as soon as the command's `permission:` is
revoked or the server is restarted with `--read-only`. Tokens also expire 30
minutes after their command finishes.

Earlier versions instead exposed `/api/open-file`, which launched an OS file
opener on the server host, and `/api/open-url`. Both are gone.

### 6. Per-request timeouts

`http.Server.ReadHeaderTimeout`, `ReadTimeout`, and `IdleTimeout` are set
to bound resource use. `WriteTimeout` is intentionally `0` (unlimited):
Server-Sent Events and command-exec output stream long-lived responses,
and a write deadline would kill them mid-flight. Slow-write protection
is provided by `IdleTimeout` and (in the future) by per-handler context
deadlines on individual mutating handlers.

## Audit logging

Every entity / relation create / update / delete is recorded as a
JSONL row under `.rela/audit/YYYY-MM-DD.jsonl`. Records carry the
operating user (`$USER`), the entry point that initiated the write
(`cli`, `mcp`, `data-entry`, `scheduler`, `desktop`), and — for
engine-initiated writes — the originating trigger or schedule.

The log is forensic, not authoritative: a process crash between the
store write and the audit append can leave a write un-audited; see
[GUIDE-audit-log] for the durability story, the JSONL schema, and `jq`
recipes for common queries.

`.rela/audit/` is gitignored by convention — audit content is
per-machine and should not be committed.

### Retention

`rela` **never deletes audit logs**. The backend rotates to a new
`YYYY-MM-DD.jsonl` file each UTC day and appends; it has no pruning,
expiry, or cleanup path. The default behaviour is therefore
retention-safe — the application cannot, on its own, drop a record
below any required retention window.

Retention is an **operational control**, owned by the deployment, not
the application. For environments subject to a security-log retention
requirement (e.g. **POLICY-017 §4 / PROCEDURE-f4cu: security logs
retained ≥ 12 months**):

- Retain everything under `.rela/audit/` for **at least 12 months**.
  Back it up or ship it off-box if the working tree is ephemeral
  (containers, CI runners, re-provisioned hosts), since the directory
  is gitignored and lives only on the local disk.
- If you prune at all, prune **only beyond** the retention window. The
  daily file naming makes this exact: delete files whose date is older
  than your window, never on a shorter `-mtime`. See [GUIDE-audit-log]
  for a compliant example.

There is no built-in enforcement of the minimum — `rela` cannot police
an operator's `rm`. The guarantee it provides is the converse: it will
not delete logs for you.

### `data-entry` user attribution

By default the data-entry server records `principal.user: "unknown"`
on every audit row — the server-process `$USER` would be misleading
for human web users. Two opt-in sources can replace the placeholder:

- **`--principal-header X-Forwarded-User`** (or any header name) on
  `rela-server`. The middleware reads the named header on every
  request and stamps its value as `principal.user`.
- **`$RELA_DATAENTRY_USER`** env var, set on the `rela-server`
  process. Useful for local development where there's no proxy.
  The env value wins over the header. It cannot be combined with
  `--jwt-*` — see *Mutually exclusive* below.

**Trust boundary**: the `--principal-header` flag is only safe
behind a reverse proxy that

1. **strips** the same header from inbound requests, and
2. **sets** it from an authenticated source (oauth2-proxy, Vouch,
   traefik forward-auth, etc.).

A direct-to-data-entry deployment must not enable this flag —
clients can spoof the header at will. If `rela-server` is bound
beyond loopback (`--bind` non-loopback) and `--principal-header`
is set, audit attribution is only as trustworthy as the network
path between the client and the proxy.

**Prefer `--jwt-*`** for anything beyond local development. The
header path fails *open* by design — an absent header yields
`unknown`, not a denial — and its trustworthiness rests entirely
on network topology. Verified JWT identity fails *closed* and
proves authenticity cryptographically. The header path is
unchanged and still supported; it is simply the weaker of the two.

**With an `acl.yaml`, `unknown` is refused.** The ACL cannot resolve
an `unknown` caller, so every `/api/` request without a user answers
401 `unauthenticated`. The error detail names the settings that
supply an identity. When `acl.yaml` is loaded and neither
`--principal-header`, `$RELA_DATAENTRY_USER` nor `--jwt-*` is set,
`rela-server` also logs a warning at startup. For local use, set `$RELA_DATAENTRY_USER`; anywhere else,
configure `--jwt-*`. Every caller acts as the `$RELA_DATAENTRY_USER`
user, so `rela-server` warns when it is set on a bind beyond
loopback.

Header values are sanitized at the middleware (trim, 256-rune cap,
control-char strip) as defense-in-depth against header-injection
corrupting the JSONL stream.

### Reserved `system:` identities

rela reserves the whole **`system:`** username namespace for its own
in-process entry points. `system:scheduler` (scheduled tasks) and
`system:provisioner` (lazy user provisioning) live there today.

These are ordinary *grantable* identities in `acl.yaml` — `rela migrate`
gives `system:scheduler` a `read: ["*"]` role so existing scheduled jobs
keep working — and the ACL resolves a principal by matching the raw
username against its assignments. It has no way to tell where a principal
came from, so without a boundary check any caller who could influence the
acting username would inherit the scheduler's grants.

So a `system:`-prefixed username arriving from a **request** is refused:

| Source | Result |
| --- | --- |
| `--principal-header` value | **403** on `/api/`, logged |
| `$RELA_DATAENTRY_USER` | **403** on `/api/`, logged |
| Verified JWT `sub` (incl. remote MCP) | **denied**, logged |

A valid signature proves your IdP *issued* the subject; it does not prove
the subject is not one of rela's internal names, so the verified path is
checked too. The asymmetry in that table is not about the reserved check:
the JWT gate answers **401** uniformly for every failed assertion, so a
reserved subject is indistinguishable from an expired or unsigned one. The
distinction is in the log, not the response.

Outside `/api/` (the SPA shell, static assets) the request is served with
the identity stripped to `unknown` rather than erroring — a misconfigured
proxy stamping a reserved name must not lock you out of the UI you need in
order to fix it. Nothing on those paths uses the principal for
authorization.

The match is **case-sensitive** and tests the prefix only: `system:`,
`system:scheduler`, `system:anything` are reserved; `System:Scheduler`,
`systemscheduler` and `my-system:scheduler` are ordinary usernames (none
of which matches an assignment key either).

> **Upgrade note.** If your IdP issues subjects that begin with `system:`,
> those users can no longer authenticate. Look for
> `rejected reserved principal` in the server log. Remap the affected
> subjects in your IdP or proxy.

`run_as:` in `schedules.yaml` is **not** affected — it is operator-authored
config read in-process, inside the trust boundary, and may name any
`system:` identity.

**`integration:` is reserved the same way.** Connector scripts run as
`integration:<name>` (for example `integration:basecamp`), set as `run_as`
on a scheduled task or a background trigger script. A connector's role
usually holds write grants and the `tag:sync` permission, so a request
naming `integration:basecamp` is refused exactly like one naming
`system:scheduler`, from every source in the table above. Only `run_as` in
`schedules.yaml` and `schema.yaml` can reach it.

The comment service refuses a `system:` author. It accepts an
`integration:` author, but no request reaches the server as one, so on the
server that rule changes nothing. Only stdio `rela mcp --run-as` can write
such a comment, for example from a coding agent; there the name is a label
the local user chose. A connector that needs to report something to people
writes a property, such as the Basecamp example's `sync_conflict`.

> **Upgrade note.** If your IdP issues subjects that begin with
> `integration:`, those users can no longer authenticate either. The log
> line is the same.

**`system:flow` is assigned by rela.** The flow engine writes flow runs
as `system:flow`, and it is the only identity that may. acl.yaml may not
assign it, `run_as:` and `--run-as` refuse it, and a request naming it is
refused like any `system:` name. See [GUIDE-flows] "Runs".

### Verified JWT identity (`--jwt-*`)

A third, **stronger** attribution source: a signed identity assertion
(an ES256 JWT) from an OIDC identity proxy such as oauth2-proxy,
Pomerium, Keycloak, and the like. Unlike `--principal-header`, this
path does not *trust* that a proxy set a header; it **cryptographically
verifies** the assertion, so a spoofed header without a valid signature
fails verification and the request is denied.

Enable it by setting all three (env fallbacks `$RELA_JWT_ISSUER` /
`_AUDIENCE` / `_JWKS_URL`):

- **`--jwt-issuer`** — the expected `iss` of the assertion.
- **`--jwt-audience`** — this server's id (the `aud` the proxy mints for
  it); enforced strictly as a confused-deputy guard.
- **`--jwt-jwks-url`** — the proxy's JWKS endpoint; the ES256 signature
  is verified against it. Keys auto-refresh, so routine rotation needs
  no restart, and the cached set survives a failed refresh — but see
  *Availability trade-off* below for the rotation-during-outage case,
  which does deny requests. A refresh failure is logged at `ERROR`.
  Must be `https` (the JWKS is the root of trust — cleartext
  would let an on-path attacker substitute a signing key; loopback URLs
  are exempted for local testing). An unreachable JWKS at startup is
  fatal — identity never silently no-ops.
- **`--jwt-header`** — the request header carrying the JWT (default
  `X-Auth-Assertion`; a leading `Bearer` prefix is stripped). Point it at
  whatever your proxy injects, e.g. a proxy-specific header or
  `Authorization`.

The verified **subject (`sub`)** — a stable, opaque user id — becomes
`principal.user`. Keying on `sub` (not email) means a user's audit
attribution and any `acl.yaml` assignments survive an email change.
The verification rejects non-ES256 algorithms (including `alg:none`),
a wrong issuer or audience, and expired or unsigned tokens.

**Other claims.** Beyond `sub`, rela projects `email`, `org_id`,
`org_slug`, `org_name` and `roles` from the verified assertion onto the
principal. All are optional
— an assertion carrying only a subject is perfectly valid, so a proxy
that models neither orgs nor roles works unchanged.

| Claim | Type | Used for |
| ----- | ---- | -------- |
| `sub` | string, required | The user id. |
| `email` | string | Lazy provisioning and the account menu. |
| `org_id` | string | Audit attribution and the account menu. |
| `org_slug` | string | Audit attribution and the account menu. |
| `org_name` | string | The org's display name in the account menu. Leave it out when the org has no name; the menu then shows the slug. |
| `roles` | array of strings | `asserted_role_assignments`, and the account menu's `admin.role` filter. |

The account menu (`GET /api/v1/_me`, and the `account:` block in
`data-entry.yaml`) only displays these claims. See GUIDE-data-entry, "Account
menu".

- **`roles`** (array of strings) can grant `acl.yaml` roles via
  `asserted_role_assignments`, letting you maintain group membership in
  the IdP instead of restating it per-user. See
  GUIDE-acl-overview.
- **`org_id` / `org_slug`** are recorded for audit attribution.
  **Nothing evaluates them** — they do not provide tenant isolation.
  See GUIDE-acl-security.

Claims are read only from a token that passed every verification step,
and only this resolver can populate them — the `--principal-header` path
carries no roles by construction. `roles` is bounded (32 entries, 256
runes each) so a malformed or hostile IdP cannot amplify one request.

Note that revocation lags: an issued assertion is honored until its
`exp`, so a role revoked in the IdP survives in rela for up to one token
lifetime. See GUIDE-acl-security.

**Mutually exclusive — JWT identity is the only identity source.**
Setting `--jwt-*` together with `--principal-header`, or with
`$RELA_DATAENTRY_USER` in the environment, is a **startup error**.
`rela-server` refuses to boot rather than run with both.

This is deliberate. These sources used to be layered in one resolver
chain, verified-JWT ahead of plain-header. That meant a JWT
verification failure fell **through** to the spoofable header:
anyone able to disrupt JWKS reachability — network egress, DNS, an
IdP outage — could convert rela from verified identity to
trusted-header identity, and rela would keep serving as if nothing
had changed. A startup warning was not an adequate mitigation,
because the downgrade happens per-request, long after anyone is
reading startup logs. Making it a hard error forces the choice at
configuration time, when it is visible.

**Fail-closed behavior.** With JWT identity enabled, every `/api/`
request must carry an assertion that verifies. An assertion that is
absent, malformed, expired, wrongly signed, or bearing the wrong
`iss`/`aud` is answered **401** — never downgraded to a weaker
identity. The 401 body deliberately carries no explanation (the
assertion is attacker-controlled input, and saying why it failed
would make the endpoint a verification oracle); the reason is
logged server-side instead.

The SPA shell (`/`) and static assets (`/static/`) are **not**
gated, so the app still loads and can render a signed-out state.
Those routes serve no entity data — every API call the SPA makes
is gated — and keeping them reachable means a misconfiguration
does not lock operators out of the surface they need to diagnose
it. The inbound IdP webhook is likewise outside the gate: it
authenticates itself by verifying a signed body against its own
audience, and will never carry an identity assertion.

**Availability trade-off.** Because identity now fails closed,
JWKS reachability is load-bearing. Two failure modes, which differ
in severity:

- **A transient JWKS blip is invisible.** The key set is cached and
  is replaced only after a refresh fully succeeds, so a failed
  background refresh leaves the last-known-good keys in place and
  verification continues unaffected. A failed refresh is logged at
  `ERROR` with the JWKS URL — worth investigating, but not by
  itself an outage.
- **Key rotation *during* a JWKS outage is an outage.** A token
  signed with a `kid` absent from the cached set triggers a
  synchronous refresh bounded by the request deadline (and by a
  5s rate-limit wait). If the JWKS is unreachable, those requests
  are denied — after a stall of up to that bound.

Operationally: alert on the JWKS-refresh `ERROR` line, and stage
key rotations so a new signing key is published and picked up by a
refresh *before* the old one is withdrawn. Denials caused by an
unreachable JWKS are logged at `ERROR`, distinctly from denials
caused by a bad assertion (`INFO`), so the two are separable when
triaging. Both classes are independently rate-sampled with a
suppressed count, so neither can flood the log during an outage,
and the residual is reported on the first successful verification
afterwards.

Note that the two classes are told apart heuristically: a failure
that cannot be positively identified as a key-retrieval problem is
classified as a bad assertion. That biases toward a missed alert
rather than a false page — both still deny — so treat the `ERROR`
line as a strong signal and the `INFO` volume as a weak one.

**Deployment.** As with any proxy-fronted setup, run `rela-server`
bound to `0.0.0.0` behind the proxy (so it accepts the forwarded
`Host`), and give the proxy's browser origin via `--allowed-origin`
so same-origin API writes are permitted. The JWT signature is the
authentication; the Host/Origin allowlists remain the browser-CSRF
defense.

### Sync clients and other machine clients

rela issues no credentials of its own. A machine client, such
as another rela that compares or copies this project's data,
authenticates at the identity edge like any user:

- **JWT mode:** the client authenticates to the OIDC proxy in front of
  rela with a machine-client credential. The proxy
  forwards a signed assertion, and rela verifies it like any other, from
  the header `--jwt-header` names.
- **Header mode:** the proxy that authenticates users also authenticates
  the client and sets the principal header.

The client is then an ordinary principal. Grant it a role in `acl.yaml`, as
for any user; it reads only what that role allows. `rela reconcile diff`
sends the credential the proxy expects, in the header `--auth-header`
names (default `Authorization`, as a bearer token). It reads the
credential from `--token-env`, `--token-file` or `--token-secret
remote_credential.<name>`. No Lua script can read a `remote_credential.`
secret. See the CLI reference.

## Access log (`--access-log`)

`--access-log` writes one line per request for operators who want request
timing, for example to report slow routes:

```text
msg=request method=GET path=/api/v1/tickets status=200 wall_ms=41.2 queries=3 db_ms=12.8
```

| Value | Destination |
|-------|-------------|
| `syslog` | The local syslog socket (`/dev/log`) with tag `rela-access`. Under systemd, read it with `journalctl -t rela-access`. The line starts at `msg=`: syslog adds its own time and priority. |
| `stderr` | Standard error, interleaved with the application log, with `time=` and `level=` like every other line. Meant for local use. |

The access log is a separate logger from the application log. Its lines
are always written at Info, so `--quiet` does not silence them. Under
`--verbose` the record is also written to the application log at Debug,
where it marks the end of the request's SQL lines.

A destination that cannot be opened stops the server at startup, before
the project is loaded, rather than leaving the log silently empty. After
startup, a failed write is dropped without a warning: if the syslog socket
goes away while the server runs, the access log stops until a restart.

Some requests carry extra fields:

- `panic=true`: the handler panicked. If that happened before a response
  was written, `status` is 500. That status is recorded, not sent: the
  connection is closed, so the client sees a reset and a proxy in front
  reports 502.
- `canceled=true`: the client went away before the server finished, for
  example because a search box sent a newer request. `status` is then 499,
  the code Caddy and nginx use for a closed client connection. It is
  recorded, not sent. If the handler had written a status anyway, that
  status is kept as `written_status`. Search and list requests log no
  warning for a cancel. Event streams always end this way and are never
  marked.
- `path_truncated=true`: the route shape was longer than 512 bytes and was cut.
  A method longer than 32 bytes is logged as `OTHER`.
- `query=...`: the request had a query string. It is logged as its shape, so a
  slow request can be traced to the list or view that sent it, for example
  `query="include=*&list_id=all_taken&page=1&per_page=100&world=actueel"`.

The event streams (`/api/events`, `/api/v1/_events`) log one line when the
stream closes. Their `wall_ms` is how long the tab kept the stream open,
not how slow the server was. Leave them out of latency reports.

What it records and what it leaves out:

- The path is logged as its route shape, without the query string. Route
  words are kept, and so are the names the configuration declares: entity
  types and their plurals, relations, properties, and the names of views,
  lists, forms, documents and similar entries. Every other segment becomes
  `*`, including entity IDs and attachment file names.
  `/api/v1/tickets/TKT-1/_attachments/screenshot/ziekmelding.pdf` is logged
  as `/api/v1/tickets/*/_attachments/screenshot/*`. An ID or file name that
  is identical to one of those words is kept as is.
- The query string is logged as a shape with the same rule. Keys are sorted.
  A key is kept when rela reads it or it is a configured name; any other key
  becomes `*`. A value is kept only when it is a paging number, `*`, or a list
  of configured names (a list id, a world, an include path, a sort). Search
  text (`q`), filter values, cursors, anchors and any other number are always
  `*`, and so is any value that could be a token.
- The application log is a separate stream. Its warnings for failed
  attachment writes and blocked requests use a coarser shape that also masks
  type names. Other error lines there can still contain the full path.
- No user, IP address, or request body.
- No SQL. `--verbose` is not a substitute: it also logs every SQL
  statement with its bound arguments.

## Query ceiling (`--query-ceiling`)

A GET or HEAD request that runs more database statements than
`--query-ceiling` (default 500) is logged as a warning in the application log,
whether or not the access log is on. The record is one line; it is wrapped
here for reading:

```text
level=WARN msg="request exceeded query ceiling" method=GET path=/api/v1/taken
  status=200 wall_ms=3400 queries=7416 db_ms=2900
  query="include=*&list_id=all_taken&per_page=100&world=actueel" ceiling=500
  top_statement="SELECT ... FROM relations WHERE from_id = $1 AND type = $2 AND to_id = $3"
  top_statement_count=1800
```

`top_statement` is the statement the request ran most often, as
parameterised SQL. It names the lookup that runs once per row. It holds no
bound values. Writes are exempt, because an import or a command may run many
statements once. Event streams are exempt, because their count covers the
whole time a tab kept the stream open. Only the database backends count
statements, so the file backend never logs this. `--query-ceiling=0` turns
the check off. The end-to-end tests fail when the server logs this warning.

The query count is safe here but not in a response. The access log never
sets the `Server-Timing` header that `--verbose` adds. A per-response
statement count can vary with rows the caller may not see, so it is an
existence side channel when sent to a client. In a log that only the
operator reads, it is not.

Operational limits:

- **One rate limit for both logs.** journald rate-limits per unit, not per
  tag. A flood of requests uses the same budget as the application log, so
  once it is exhausted, warnings and errors are dropped too. The tag only
  separates the logs when reading. If the server is reachable without
  authentication, raise `LogRateLimitBurst=` on the unit or put an
  authenticating proxy in front.
- **Writes are synchronous.** Each line is written before the response is
  finished. If journald stalls, requests stall with it.

## Access control (`acl.yaml`)

rela-server enforces a declarative ACL at every write entry point, and — when
a policy is configured — filters reads. The policy lives at `acl.yaml` at the
project root (alongside `schema.yaml`). Three modes:

| Mode | How | Behavior |
|---|---|---|
| **Open** (default) | No `acl.yaml` present | Every authenticated request can write. Reads have no filtering. Suitable for single-user local projects. |
| **Read-only** | `rela-server --read-only` or `RELA_READ_ONLY=1` | Every write returns HTTP 403; reads unaffected. Useful for demos, maintenance, observe-only deployments. Wins over `acl.yaml` — explicit flag overrides policy. |
| **Policy** | `acl.yaml` present | Writes are gated by role assignments and delegate permissions. Reads are filtered on the data-entry HTTP surface: per-entity GETs 404 like not-found for hidden entities; lists / pagination / `?include=` / `/_position` / `/_search` return only the visible subset; and `visible:`-denied properties are redacted from every response body. MCP read surfaces are not yet filtered. See [GUIDE-acl-security]. |

A startup warning fires when the server binds **beyond loopback**
(`--bind` non-loopback) **without** `acl.yaml` AND **without**
`--read-only` — that combination means anyone reachable on the
network can write to the project.

**Configuring the policy** — roles, per-verb grants, delegate-X tamper
resistance, group membership (`member-of`) hardening, the trust boundary on
`principal.user`, and the field-/option-/relation-level affordances driven by
`fields:` / `visible:` / `options:` / `relations:` grants — is covered in
[GUIDE-acl-overview] (the model) and [GUIDE-acl-security] (operator
hardening). The rest of this section documents only what the ACL **covers as a
defense** in the server threat model.

### What the ACL covers

- ✅ Write authz at every `Manager.{Create,Update,Delete}{Entity,Relation}` + `RenameEntity`.
- ✅ HTTP 403 with a problem+json body with `detail`, `rule_kind` and `rule_id`.
- ✅ Audit log records every deny as `denied-write` (see [GUIDE-audit-log]).
- ✅ Data-entry SPA hides entity-CRUD write controls based on the
  per-resource `_actions` verdict map — read-only mode produces a
  UI with no "+ New", delete, or Edit buttons for entities,
  driven by the ACL with no frontend flag. Deferred phase-2 sites
  (Lua command buttons, settings / theme / git writes, relation
  add/remove inside form widgets) remain visible and 403 at the
  server on click; later phases gate them as new verbs land.
- ✅ Field-, option-, and relation-level affordances driven by
  per-role `fields:` / `visible:` / `options:` / `relations:` grants
  with optional `when:` predicates. See [GUIDE-acl-security].
- ✅ **Entity-level read filtering** on the data-entry HTTP surface.
  Per-entity GETs 404 like not-found for hidden entities; lists,
  pagination, `?include=` neighbours, `/_position`, and `/_search`
  return only the visible subset. See [GUIDE-acl-security].
- ✅ **Property-level redaction** (`visible:` grants) on every
  data-entry HTTP read. A field denied by `visible:` is omitted from
  the response `properties` map on per-entity GET, list rows,
  `?include=` peers, and `/_search` results — not just the write
  form. When the hidden field is the display property, the title
  falls back to the entity ID so the redacted value can't leak
  through `_title`.
- ✅ **`/_search` is not a hidden-field oracle.** A search whose only
  match is a `visible:`-hidden property drops the hit rather than
  confirming the value by returning the entity; a hit that also matched
  a visible field (or id/content) still surfaces, body redacted. See
  [GUIDE-acl-security].
- ✅ Group expansion (`member-of`, transitive) and inherited local
  roles (containment, via `inherit_roles_through`). Direct local
  roles are honored as well.
- ✅ **Reserved names.** Names starting with `_` belong to rela: the
  `_flow-run` type and its `_carries` and `_produced` relations. acl.yaml
  may not name them or declare a role starting with `_`, and `"*"` does
  not cover them. Only `system:flow` writes them, also without acl.yaml
  and under `rela.bypass_acl(...)`. A run is readable exactly when its
  subject is.
- ✅ **`visible:` keys use the canonical type name.** A `visible:` or
  `redact:` key that names a type through an alias fails to load; it
  would otherwise restrict nothing.
- ❌ **MCP read surfaces are not yet ACL-filtered.** `show_entity`,
  `list_entities`, `search_entities`, and the trace tools return
  full entity bodies with no entity-level gate and no `visible:`
  redaction. The MCP server is local-only (stdio), so this is an
  accepted gap at this stage, tracked as a follow-up. Do not expose
  the MCP transport to an untrusted caller while relying on `visible:`
  for confidentiality.
- ❌ MCP transport intersection (filtering the tool list per principal) — deferred to a follow-up.

> **`_actions` is a UI hint, not an authorization layer.** The
> data-entry server re-authorizes every write — a client that
> bypasses the affordance map (forges `delete: true` and issues
> DELETE anyway) gets the same `403` the policy would have produced
> for any other denied request. The scope of the affordance
> invariant is HTTP write endpoints reached by the SPA; MCP / Lua /
> scheduler write paths share the same enforcement but do not emit
> or consult `_actions`.

## Running a UI dev server on another origin

The web UI lives in the
[rela-deck](https://github.com/sourcehaven-bv/rela-deck) repository. If you
run a UI dev server, such as Vite on `http://localhost:5173`, requests to the
Go backend will carry `Origin: http://localhost:5173`, which is **not** in the
default allowlist. Tell `rela-server` to permit that origin:

```sh
rela-server --allowed-origin http://localhost:5173
```

The flag is repeatable. Each value must be a complete origin
(`scheme://host:port`).

## Calling the API from curl, scripts, or non-browser clients

The Origin allowlist treats requests with no `Origin` and no `Referer` header
as cross-origin and rejects them with `403 forbidden` and reason
`origin_missing`. This catches `<img src=...>` style attacks where the
attacker has set `Referrer-Policy: no-referrer` to strip both headers.

A few paths are exempt for a client that is provably not a browser: one that
sends no `Origin`, no `Referer`, no cookie and no `Sec-Fetch-Site`
header. Every current
browser sends `Sec-Fetch-Site`, and script cannot remove it. The exempt paths
are the ones a command-line client needs:

- the entity and relation routes, `/api/v1/{plural}/...`, including
  attachments;
- `/api/v1/_schema` and `/api/v1/_openapi.json`;
- the event stream `/api/v1/_events` and its live subscriptions, the
  caller's account `/api/v1/_me`, the inbox `/api/v1/_inbox`, and running
  an action at `/api/v1/_action/{id}`;
- the batch create, records, leases and reconcile routes;
- the calendar feeds, CalDAV and remote MCP.

So `curl`, [restish](restish.md) and the `@sourcehaven-bv/rela-client` TypeScript package
work on those paths without extra headers. Every other `/api` path, such as
`_config` or `_search`, still needs an allowed `Origin`:

```sh
curl -H 'Origin: http://localhost:8080' http://localhost:8080/api/v1/_config
```

The exemption only skips the same-origin check. The JWT gate and the ACL
apply as usual.

## Troubleshooting

**"403 forbidden" with reason `host_not_allowed`** — your client sent a
`Host` header that doesn't match the bound address. If you're hitting the
server from another machine, either rebind to that interface (`--bind ...`)
or check whether DNS rebinding is in play.

**"403 forbidden" with reason `origin_not_allowed`** — your client sent an
`Origin` header that isn't in the allowlist. Add it via `--allowed-origin`
or run from a same-origin context.

**"403 forbidden" with reason `origin_missing`** — neither `Origin` nor
`Referer` was present. See "Calling the API from curl" above.

**SSE / live reload not working with a UI dev server** — check that the dev
server's proxy forwards the event stream and that you passed
`--allowed-origin http://localhost:5173`.

## Tenant mode (SaaS profile)

`-tenant-mode` (or `RELA_TENANT_MODE=1`) is the switch for a hosted
deployment, where one `rela-server-postgres` process serves many
organizations. See [postgres-backend.md](postgres-backend.md#tenant-mode)
for how tenants are found and provisioned. There is no second switch. Tenant
mode also turns off or narrows each feature that is unsafe when tenants share
one process and one project directory. Every restriction fails closed. The
server logs each one once at startup.

| Feature | In tenant mode |
| --- | --- |
| Lua `http.*` | Strict address policy: only public addresses, plus the destinations in `-lua-http-allow`. Startup fails if the strict policy is not installed. |
| `commands:` in `data-entry.yaml` | Off. `POST /api/command/...` answers 403 with code `commands_disabled_in_tenant_mode`. The UI offers no command buttons. |
| `/api/git/sync` | Off. Sync answers "git not configured" and the status reports git as unavailable. |
| `.rela/secrets.yaml`, `.rela/ai.yaml` | Withheld unless `-tenant-shared-host-config` is set, also after a schema reload |
| `.rela/mail.yaml` | Shared, with its SMTP password |
| Remote MCP | Serves no Lua tool |
| Webhooks (`/hooks/...`) | A request without a verified assertion gets 401 |
| Scheduler | Not started by the server |
| CLI, CLI scheduler, stdio MCP | Same Lua HTTP policy and host config rules as the server |

### Lua HTTP destinations

Tenant mode sets the strict
[destination address policy](lua-scripting.md#destination-address-policy).
A script may reach public addresses only. Loopback, private ranges and the
other special-purpose ranges are refused, so a script cannot reach the server
itself or the operator's internal network. Proxy variables in the environment
are ignored.

To keep a named internal service reachable, pass `-lua-http-allow` (or
`RELA_LUA_HTTP_ALLOW`). It takes a comma-separated list of CIDRs, IP
addresses and `host:port` entries:

```sh
rela-server-postgres -tenant-mode -lua-http-allow '10.1.0.0/16,idp.internal:8443' ...
```

An entry that does not parse stops the server at startup. The allowlist
never reopens an address that is always refused, such as the cloud metadata
service. Outside tenant mode the flag is refused: there the policy is not
strict, so an allowlist would suggest a restriction that does not exist.

### Configured commands

A configured command runs a shell script in the project directory, and every
tenant shares that directory. In tenant mode the server therefore refuses
every command, whatever `acl.yaml` grants. The refusal is a 403 with the error
code `commands_disabled_in_tenant_mode`. The command list is empty, so the UI
shows no command buttons. At startup the server logs how many configured
commands it turned off.

### Git sync

Git sync commits and pushes the shared project directory, which in tenant
mode holds no tenant data. The server never wires it up in tenant mode.
`POST /api/git/sync` answers "git not configured", and the git status
reports it as unavailable.

### Operator secrets and AI

`.rela/secrets.yaml` and `.rela/ai.yaml` hold the operator's own credentials.
They are the same for every tenant. In tenant mode they are withheld by
default:

- In Lua, reading `rela.secrets.<name>` raises an error that says the secrets
  are not shared in tenant mode and names `-tenant-shared-host-config`. This
  holds for every script: automations, schedules, actions, document renders
  and webhook scripts. A process in tenant mode refuses to start a script
  that has no host config, instead of reading the shared `.rela` directory.
  Every index raises, so `rela.secrets.x or "default"` fails too rather
  than taking the default. `pairs(rela.secrets)` yields nothing and does
  not raise.
- `ai.*` does not raise. It returns `nil` and an error table of kind
  `not_configured` with the same reason, so check the error.
- Flows and connections that need a secret fail with that error. The token
  broker reports that no connection is configured.
- Remotes in `remotes.yaml` sync from the scheduler, which the server does
  not start in tenant mode.

To share them with every tenant, set `-tenant-shared-host-config` (or
`RELA_TENANT_SHARED_HOST_CONFIG=1`). Do this only when every tenant may use
those credentials: an operator-authored script then uses them on any tenant's
data. Outside tenant mode the flag is refused.

Mail is always shared. `.rela/mail.yaml` is the operator's outgoing mail
service, and its SMTP password in `secrets.yaml` stays available to the mail
transport even when the secrets are withheld from scripts.

### Remote MCP, webhooks and the scheduler

- Remote MCP (`-mcp`) never serves `lua_eval` or `lua_run`. Tenant
  mode does not change that; the test pins it for a tenant's MCP endpoint.
- Webhooks need a verified assertion in tenant mode, like every other route
  that reaches a tenant. An unauthenticated `POST /hooks/<name>` gets 401.
- The server does not run the scheduler in tenant mode. Run one scheduler
  per tenant with `rela-postgres --tenant <org_id> scheduler` (see
  [postgres-backend.md](postgres-backend.md#operator-commands-in-tenant-mode)).
  The CLI, the scheduler and stdio MCP need `--tenant` for every command that
  touches data, and `rela-docs` refuses tenant mode.
- The CLI applies the tenant profile to every command that opens a tenant,
  the scheduler and stdio MCP included. Lua `http.*` is strict, with the
  destinations in `RELA_LUA_HTTP_ALLOW`; an entry that does not parse fails
  the command. `.rela/secrets.yaml` and `.rela/ai.yaml` are withheld unless
  `RELA_TENANT_SHARED_HOST_CONFIG=1`. Stdio MCP offers `lua_eval` and
  `lua_run` to the operator who started it, and those run under the same
  profile.

### Limits that apply in every mode

These bounds do not depend on tenant mode:

- Lua `http.*` always refuses link-local addresses, the cloud metadata
  service, unspecified, multicast and broadcast addresses. It also refuses
  them in IPv4-mapped, NAT64 (`64:ff9b::/96`, `64:ff9b:1::/48`),
  IPv4-compatible and 6to4 form.
- Every script has a timeout, a call-stack limit, a value-stack limit and a
  16 MiB cap on the strings that `string.rep`, `string.format` and
  `table.concat` build. Total script memory has no limit, so run the server
  with `GOMEMLIMIT` or a container memory limit. See
  [Resource limits](lua-scripting.md#resource-limits).

Outside tenant mode, Lua can still reach loopback and private addresses.
Single-team deployments call local services and internal APIs from scripts,
and the Lua guide documents that.

### Known gaps in tenant mode

- **Queued mail can be lost on eviction.** The mail outbox is in memory, one
  per resident tenant. When the host evicts an idle tenant, mail still queued
  for it is lost.
- **Flows of an evicted tenant wait.** The flow worker runs only while its
  tenant is resident. A flow step that is due while the tenant is evicted
  runs when the tenant is next opened.

## Residual risks and known limitations

The following risks are **not** fully mitigated by the defenses above. They
are documented here so operators can make informed decisions.

### TOCTOU window on command file downloads

There is a time-of-check / time-of-use window between the containment check
(when a download token is minted) and the file being opened (when someone
clicks Download). An attacker with local filesystem write access could swap a
contained path for a symlink during that window.

This is an accepted residual because:

- The local filesystem is the trust boundary. Anything that can write files
  into your project can also edit the `commands:` configuration that decides
  what runs in the first place.
- Closing it would mean holding an open file descriptor for every reported
  file, for as long as its token lives.

### No authentication *by default*

In the default single-user deployment there is intentionally no login. The
trust boundary is "anything running as the current user on this machine."
Per-instance session tokens (defense in depth on top of the Origin allowlist)
are tracked as a follow-up.

This is a statement about the **default**, not a limit of the server. Two
opt-in identity sources exist, and a multi-user or network-reachable
deployment should use one:

- `-jwt-issuer` / `-jwt-audience` / `-jwt-jwks-url` — verify a signed
  assertion against the IdP's JWKS. Fail-closed: an unverified request to
  `/api/` is refused, with no fall-through to a header.
- `-principal-header` — trust a header set by a fronting proxy. Only as
  trustworthy as that proxy; it is refused alongside the JWT flags precisely
  so a JWKS outage cannot silently downgrade to it.

Remote MCP (`-mcp`) requires the JWT form specifically — see above.

To try the JWT form locally, or to see what a proxy must send, run the
reference proxy in
[examples/jwt-proxy/rela_jwt_proxy.py](https://github.com/Sourcehaven-BV/rela/blob/develop/examples/jwt-proxy/rela_jwt_proxy.py).
It publishes a JWKS, signs an ES256 assertion with `iss`, `aud`, `sub`, `iat`
and `exp` for every request, and forwards the request to rela in
`X-Auth-Assertion`. It signs every request as one fixed user, so use it only
for testing.

### Configured commands are remote-code-execution by design

The `commands` section of `data-entry.yaml` lets you wire up arbitrary
shell scripts that run with your user privileges. Be careful what you put
there. The `/api/command/` endpoint is `POST`-only and protected by the
Origin allowlist, but the scripts themselves are still trusted code.
In tenant mode every command is refused (see
[Tenant mode](#tenant-mode-saas-profile)).

Because a command is arbitrary shell execution, `rela-server` gates
`/api/command/` by the active access-control mode and the bind:

| Mode | Bind | Command execution |
| --- | --- | --- |
| **Policy** (`acl.yaml`) | any | Governed: a command runs only when its `permission:` is set **and** held by the caller. `context: view` commands are denied (no fine-grained control yet). |
| **Read-only** (`--read-only`) | any | Denied — read-only means no execution. |
| **Open** (no `acl.yaml`) | loopback | Ungated (the server host is your own machine). |
| **Open** (no `acl.yaml`) | non-loopback | **Denied by default.** |

The last row is the important one: on a network bind with no `acl.yaml`,
command execution is **refused**, because any client that can reach the
server could otherwise run an arbitrary shell script. To restore ungated
commands on such a bind you must either add an `acl.yaml` (and gate each
command with a `permission:`) **or** opt in explicitly with:

```sh
rela-server --bind 0.0.0.0 --port 8080 --allow-unauthenticated-commands
# or: RELA_ALLOW_UNAUTHENTICATED_COMMANDS=1
```

Only use `--allow-unauthenticated-commands` for a **single-user**
deployment that is isolated at another layer — Docker port-publishing
scoped to a trusted host, a host firewall, or a reverse proxy that
authenticates every request. It is the command-authorization analogue of
[`--unconfined-commands`](transforms.md) (which disables the *sandbox*):
the platform refuses the risky thing by default, and a host that isolates
elsewhere asserts that explicitly. When the override is active the server
logs a prominent warning at startup. Loopback binds and any deployment
with an `acl.yaml` never need this flag.

> **Upgrade note.** Earlier versions ran configured commands ungated on
> *every* bind when no `acl.yaml` was present. A non-loopback deployment
> that relied on that now refuses commands until you add an `acl.yaml` or
> pass `--allow-unauthenticated-commands`. This is deliberate — the old
> default exposed unauthenticated shell execution to the network.

### Remote MCP serves every tool except Lua, unless limited

Remote MCP (see [mcp-server.md](mcp-server.md#remote-mcp-over-http)) serves the
MCP tool set over HTTP, except the Lua tools (`lua_eval`, `lua_run`).
A script is caller-supplied code that runs in the server process,
so a remote caller could use it to exhaust server resources. Lua tools are
opt-in per server (`WithLuaTools`), and only local stdio opts in. Every call is
authenticated (the flag refuses to start without verified JWT identity),
authorized by the same ACL as the web API, and audited as the requesting
principal — so a remote caller can do exactly what that person could do
through the UI, no more.

Tenant mode serves the same tool set, so a tenant's remote MCP endpoint has
no Lua tool either.

The endpoint is on when no source turns it off and at least one turns it on.
The sources are the `-mcp` flag, `RELA_MCP`, and `remote_mcp.enabled` in
`.rela/config.yaml`. An off from any of them wins, so on an instance that must
never serve MCP, write `remote_mcp.enabled: false` in its config file. A flag
or variable added to the environment later cannot turn it back on. See
[Turning it on and off](mcp-server.md#turning-it-on-and-off).

`remote_mcp.tools` limits the tools the endpoint serves, with an `allow` list,
a `deny` list, or both (see
[Limiting the tools](mcp-server.md#limiting-the-tools)). An unknown tool name
stops startup, so a typo cannot leave a tool on. Without a list, every tool
except Lua is served, and a new tool added in a later release becomes remotely
reachable on upgrade. Use `allow` for an endpoint that must not write. The
filter does not limit reads: MCP resources and prompts still read what the
caller's ACL allows, so `acl.yaml` remains the read boundary.

Two related gaps, both deliberate and tracked:

- **No RFC 9728 discovery from rela itself.** rela's 401 carries at most
  `WWW-Authenticate: Bearer` (when the assertion header is `Authorization`),
  never a `resource_metadata` parameter, so a client cannot discover the IdP
  from rela. A proxy can add it by answering a request without
  credentials with the protected-resource metadata for that path. Usability, not confidentiality.
- **`acl.Request` is not goroutine-safe.** One is attached per HTTP request
  and memoises global roles without synchronisation. Nothing in the current
  handler fans a JSON-RPC batch across goroutines, so this is latent rather
  than live — but it constrains how batch dispatch may be implemented.

### `--config-editing` lets a principal rewrite the configuration

`--config-editing` turns on the in-app
[Configure space](data-entry.md#configure-space). It is off by default. When it
is on, `/api/v1/_configure` lets a principal holding `config:edit` do three
things:

- rewrite `schema.yaml` and `data-entry.yaml`;
- run data migrations that rewrite stored records without per-record ACL
  checks;
- switch the running server to the new configuration.

So a holder of `config:edit` is equal to an administrator. Grant it only to
people you trust to administer the project.

The server refuses to start the feature without two safeguards:

- **An `acl.yaml`.** Without one, every principal holds every permission, so
  anyone who can reach the server could edit the configuration.
- **An identity source** (`-jwt-*`, `-principal-header`, or
  `$RELA_DATAENTRY_USER`). The permission check needs to know who is asking.
  The Configure API refuses an unknown principal. `$RELA_DATAENTRY_USER` is
  accepted on a loopback bind only: it verifies nobody, so beyond loopback it
  would give `config:edit` to everyone who can reach the server.

The permission must be granted by name; `*` does not grant it, and a client
acting for a user never holds it. See
[acl-security.md](acl-security.md#configuration-editing-configedit).

What the feature does not expose:

- Settings that run code or reach external commands stay locked: Lua,
  `scan_cmd`, transforms, attachment policy, actions and commands. A principal
  with `config:edit` cannot use the Configure space to run a command.
- Settings that control access stay locked: transition guards and
  `permission:` entries. `acl.yaml` cannot be edited in the app.
- Every save and every refused save writes a `config-edit` audit record.

Without the flag, every `/api/v1/_configure` endpoint returns 404.

### Co-editing WebSocket (`/api/v1/_collab/`)

Co-editing of entity bodies uses one WebSocket endpoint,
`/api/v1/_collab/{type}/{id}`. The browser does not apply the same-origin
policy to WebSocket upgrades, so the handler checks `Origin` itself with
the same allow-list as `requireSameOrigin`. A missing or foreign `Origin`
gets 403.

- **Access:** joining needs read access to the entity, and sending changes
  needs update access. Both are checked again every 30 seconds, and a
  connection ends after 2 minutes and reconnects. It uses the existing
  data-entry login; there is no separate one.
- **Identity:** the server sets the name on each editor's cursor from the
  signed-in user. Read-only viewers see the cursors but send none.
- **Reverse proxy:** the proxy must forward the `Upgrade` and `Connection`
  headers and allow a connection to stay open for at least 2 minutes. With
  the postgres backend on several nodes, route all requests for one entity
  to the same node (sticky routing), because each node keeps its own rooms.
- **State and backup:** rooms live in memory only. Text reaches the store
  through the normal save, so there is nothing extra to back up.
- **Logging:** request stats skip `/api/v1/_collab/`, because a connection
  is long-lived. Saves are audited like any other update. The relay logs
  messages it drops or refuses at debug level, without their content.
- **Monitoring:** no new checks or thresholds are needed. A failing relay
  shows as editors falling back to editing alone, and saves keep working.
- **Forked relay:** the relay is a fork of `provider/websocket` from
  `github.com/reearth/ygo`, kept in `third_party/ygows`. The vulnerability
  scans see only the ygo version in `go.mod`, not the fork, so two checks
  keep the fork visible. A test fails when `go.mod` names a ygo version
  other than the one the fork was taken from, so an upstream release cannot
  be merged until the fork is re-synced. A daily job in
  `.github/workflows/security.yml` asks OSV for advisories on the fork's
  base version and opens a `security` issue when one may touch the relay.
  `third_party/ygows/README.md` describes how to re-sync and triage.

## Reporting vulnerabilities

If you discover a security issue not covered here, please open an issue
on the GitHub repository or contact the maintainers privately.
