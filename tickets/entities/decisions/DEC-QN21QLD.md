---
id: DEC-QN21QLD
type: decision
title: Public pkg/ surface for the data-entry module
context: The data-entry SPA and desktop move to their own repository and cannot import rela internals.
consequences: Five pkg packages; the UI moves to rela-deck; a Halyard-based rela-sail follows and runs beside it.
date: "2026-12-01"
status: accepted
---

## Decision

Rela offers the data-entry module a public Go surface of five packages under
`pkg/`. The data-entry module (`internal/dataentry`,
`internal/dataentry/uiconfig`, `cmd/rela-desktop`, and later the UI-enabled
server) imports only these, the standard library and third-party modules.

| Package | Contents | Built from |
| --- | --- | --- |
| `pkg/apiwire/v1` | JSON wire DTOs of `/api/v1` (`Entity`, `Config`, `AppConfig`, `QuickEntry`, ...). | `internal/apiwire/v1`, moved verbatim. |
| `pkg/uihost` | The UI seam: `UI` interface, `Host` struct, `Builder`, `APIRoute`, `Appearance` reads and writes, `Snapshot` (config plus a `SchemaSummary` DTO of type, property and relation names and enum values), `WriteJSON`, `WriteJSONError`, `WriteV1Error`, limits, sentinel errors, `ProjectFiles` (consumer-side, Open and Stat only). | The types now in `internal/httpapi/router.go`, `uihost.go`, the JSON writers, and the settings type list now built from `*metamodel.Metamodel` in dataentry. |
| `pkg/uihost/uiconf` | data-entry.yaml data the UI reads: `Config`, `AppConfig`, `AccountConfig`, `PaletteConfig`, `UserDefaults`, `ThemeManifest`, the UI validator registration and its helpers, account and theme validators, limits. | `internal/dataentryconfig`, as type aliases and wrapper functions. |
| `pkg/relaapp` | `Open(ctx, dir, ...Option) (*Project, error)` for a networked server, and `OpenLocal(ctx, dir, ...LocalOption) (*LocalProject, error)` for an in-process single-user host. `Project`: `Handler(ui uihost.Builder) (http.Handler, error)`, `Start(ctx) <-chan struct{}`, `NeedsSetup() bool`, `Schema() uihost.SchemaSummary`, `Root()`, `Name()`, `Close() error`. `LocalProject` adds `Notices(ctx, func(Notice))` and `Settings() *Settings`. | `appbuild`, `httpapi`, `dataentrywire`, `scheduler`, `desktopnotify`, the desktop wiring in `cmd/rela-desktop/main.go`. |
| `pkg/relaapp/document` | sqlite document and database actions on a closed project: `Create`, `ImportConfig`, `ExportConfig`, `ImportData`, `ExportData`, each returning a `Report` DTO and taking the exclusive lock itself. | `appbuild` document helpers, `fsimport`. |
| `pkg/relaserver` | `Main(ctx, args []string, ...Option) int` with `WithUI(uihost.Builder)`. | `cmd/rela-server` (its `package main` becomes a thin caller). |

Desktop-only delivery (OS notifications, badges, windows, menus) moves with
`cmd/rela-desktop`. Rule evaluation for notifications stays in rela:
`internal/desktopnotify` runs as the bound principal over the visibility reader
inside `LocalProject.Notices`, and its `state.KV` tracker stays internal.
`Notice` carries the project path, the rule name and a title the principal may
read. `hostconfig`, `secrets`, `tokenstore`, `ai` and `mail` stay in rela; the
desktop reaches them through `LocalProject.Settings()`, whose methods take and
return DTOs, never return a secret value (only set or unset), and validate
inside rela. The keychain enters as a consumer-side interface,
`relaapp.Keychain{Get, Set, Delete}` over byte blobs; rela adapts it to
`tokenstore`.

`Project`, `LocalProject`, `Settings` and the `document` package are separate
types so that no one type accretes the desktop's needs (plimsoll: 20 exported
methods, 20 fields).

### Rules for the surface

- Consumer-side interfaces: each `pkg` package declares the one-to-three method interfaces it takes
(`uihost.ProjectFiles`); rela's implementations satisfy them.
- No service locator: `relaapp.Project` exposes behaviour (serve, run, close), not collaborators. It
never returns a store, entity manager, ACL, searcher or `*httpapi.App`.
- No leaked internal types in signatures, except the data aliases listed below. Returned values are
DTOs.
- Constructors reject nil: `relaapp.Open` and `OpenLocal` reject an empty dir; `Handler` returns
an error for a nil UI builder; option funcs that take a collaborator reject nil.
- An archguard test forbids exported `pkg/**` signatures from naming `store`, `entitymanager`,
`acl`, `visibility`, `search`, `tracer` or `httpapi` types, so no getter can
hand out a collaborator later.
- A golden API snapshot (built with `go/types` from `go list -export` data per `pkg` package, including reachable named types) is checked in CI from PR 1, so a change to
an alias target shows up as a public API change.
- Capture state once: `Host.State` returns one `Snapshot` per request, as today.

### Security boundary

The data-entry module is linked in, so it is trusted code. The facade guards
against mistakes and keeps the security wiring in one place; it does not defend
against a hostile linked module.

- Identity binding stays in rela. `Handler` builds the router with the principal resolver, JWT gate
and ACL request that rela wires; `Start` passes `appbuild.IdentityBinder` to the
scheduler. No option accepts a binder, an `acl.ACL`, a reader, a store or an
allow-all capability.
- UI API routes (`UI.MountAPI`, `Host.Routes`) are registered on rela's `/api/` mux, behind the
same principal stamping, JWT gate and ACL request as `/api/v1`.
`TestRouter_UIAPIRouteRefusedWithoutIdentity` proves that such a route reached
without a principal is refused with 401 and its handler never runs;
`TestRouter_UIAPIRouteRunsBehindACL` proves it sees only the caller's grants.
- UI asset routes (`UI.Mount`: `/static/` and `/_custom/`) and the `/` shell sit on the outer mux.
They are NOT behind the JWT gate or the ACL; the JWT gate and the ACL request
cover `/api/` paths only. The Host allowlist (DNS-rebinding guard, on a loopback
bind) still applies to them; the Origin check does not, because it covers
`/api/` only. This is acceptable because they serve no entity data: `/static/`
is the built SPA, and `/_custom/` serves operator files from `custom/`, which
are configuration and not a secret (AGENTS.md). `/_custom/` refuses names with a
dot segment and reads through the rooted filesystem. This is the same exposure
as before the UI moved out of httpapi.
- Local behaviour is structural, not an option on a networked server. Ungated commands and the
local fallback principal (`principal.SystemUser()`, tool desktop;
`$RELA_DATAENTRY_USER` keeps precedence) exist only on `OpenLocal`. `OpenLocal`
takes no JWT, principal-header or tenant settings, so no network identity source
can coexist with the fallback. `relaserver` never calls `OpenLocal`, pinned by
an archguard test. The desktop serves the handler in-process through the Wails
asset server, as today.
- Settings (host config, secrets, tokens, AI, mail test) exist only on `LocalProject`, never return
a secret value, and are never mounted on an HTTP route by rela.
- The UI receives the `Host` it gets today. Appearance writes keep the `settings.edit` check inside
the closures rela builds. `Host.Files` stays confined to the project's `custom/`
directory and theme assets through the rooted filesystem; `.rela/` is not
reachable. `TestCustomFiles_RootedAtCustom` refuses traversal, absolute and dot
names; `TestCustomFiles_RefusesEscapingSymlink` refuses a symlink out of the
project.
- `Host.InternalError` (rela's writer) answers a 500 with a fixed message; the cause goes to the server log, never to the client. Identity faults stay 401 through rela's ACL middleware.
- `uihost.SchemaSummary` carries metamodel names and enum values only. Per AGENTS.md the
configuration is not a secret, so the DTO needs no per-principal filtering.

### Amendment: edge-bound reads (TKT-DL479UE, 2026-12-03)

`Host` may carry a capability that reads project data, if it refuses every
caller that did not pass rela's `/api/` identity edge. It still carries no
reader, store or ACL. Two fields do this:

- `Host.API` is an in-process `http.RoundTripper` over the `/api/v1` routes and
rela's UI routes (`_sidebar`, `_dashboard`, ...). It never serves a UI's own
`MountAPI` routes or `_events`. The `/api/` subtree marks each request's context
with the time it passed the JWT gate, the principal stamp and the ACL request.
`Host.API` answers 401 `api_edge_required`, before any handler runs, when the
mark is missing, older than `uihost.APIEdgeMaxAge` (one minute), or the
credential on the context has expired. So a `Mount` handler, a background
context or a long-lived stream context cannot read through it. The mark also
records whether the edge request was a write; a write through `Host.API` from a
context whose edge request was a read answers 405 `api_edge_read_only`, so a GET
handler or a watch round cannot write as the user. It reuses the bound ACL
request and resolves no identity of its own. Answers are buffered with a 32 MiB
cap; a handler panic is an error, not a crash.
- `Host.Watch` runs a live subscription for the principal of an edge-marked
context, with the same path allowlist and caps as `PUT
/api/v1/_events/{conn}/subscriptions` (16 per stream, 64 per principal across
streams). Each round's context is built like a live replay's: the stashed
principal, a fresh edge mark, no bound request. So identity is resolved again
per round and a membership change applies on the next round. The first round,
with every key, runs once the baseline is taken. A round ends at the credential
expiry. Watch returns nil at the caller's context end, `ErrWatchExpired` at
credential expiry and `ErrWatchConfigChanged` on a config change. Watch accepts
exactly the callers `/api/v1/_events` accepts, the anonymous caller included: in
rela's default open mode a UI stream is live without a named user. A mode that
refuses anonymous callers refuses them at the `/api/` edge, before Watch runs.
Anonymous callers share one identity, as on `_events`: the 16-per-stream cap
applies, the 64-per-identity cap does not, and the gantt cap bounds them all
together. In open mode every user is that one identity, so four gantt
subscriptions are the limit for the whole server; a watch past it is refused
with `too_many_gantts` (accepted limit). A watch round reads through the
loopback, so its reads are not shared between connections as `_events` replays
are; at most four such reads run at once across every watch. A UI's own work in
a round holds no slot.

Tests: `TestUILoopback_RefusesOuterMuxCallers` (header, JWT and open-ACL modes),
`TestUILoopback_ServesCallerGrants`, `TestWatch_RoundsResolveIdentityAfresh`,
`TestWatch_Refusals`, `TestWatch_AnonymousInOpenModeIsLive`,
`TestWatch_AnonymousRefusedWhereEventsRefuses`,
`TestWatch_AnonymousSkipsIdentityCap`,
`TestWatch_ConcurrentRoundReadsAreBounded`.

### Data aliases in phase 5

Aliases: `apiwire/v1.Warning = entity.Warning`, the `apiwire/v1` types that name
`dataentryconfig` and `actionproposal` structs, and in `pkg/uihost/uiconf`
`Config`, `AppConfig`, `AccountConfig`, `PaletteConfig`, `UserDefaults`,
`DefaultOverride`, `ThemeManifest`, `UISection` from `dataentryconfig`. `uiconf`
also exports `RegisterUIValidator`, `UnknownKeysIn`, `UnknownKeysInList`,
`ValidAccountLink`, `ValidContactEmail`, `ValidateThemeManifest`, the account
limits and `ConfigFile`; `uihost` exports `PermSettingsEdit` (its own string,
pinned to `acl.PermSettingsEdit` by `TestUIHost_PermSettingsEditMatchesACL`). An
alias is legal across modules and keeps one definition, so the YAML parser and
the UI cannot drift. These aliases are pure data (exported fields, no methods
that reach a store). Phase 6 may replace them with owned types; doing so is a
breaking change and follows the policy below.

### Compatibility policy

- `pkg/` follows the module's semver. Until rela 1.0 a minor release may break `pkg/`, and the
release notes list every break under "Go API".
- Stable: exported identifiers of `pkg/apiwire/v1` (they mirror `/api/v1`, which only grows),
`uihost.UI`, `uihost.Host` field set (fields are only added), `relaapp.Open` and
the `Project` methods. Options are added, never changed.
- Not stable: anything named `Experimental*`, and alias targets' unexported behaviour.
- rela-server's flags and environment variables are the contract of the binary, versioned with
it. `relaserver.Main` forwards them and adds no Go-level contract beyond its
options.
- The data-entry repo pins a rela version in `go.mod`; a rela PR that changes `pkg/` runs the
data-entry build in CI once the repo exists (phase 6).

### Placement after the split

- rela ships `rela-server` headless (API only, `-tags headless` today becomes the default) with
tenant mode and `tenanthost`, because tenant mode is server infrastructure, not
UI. Tenant mode gets its static shell, shell boot and collab build id from the
`UI` the caller passes, so the UI repo supplies them. Headless is the absence of
`WithUI`; the `Headless` build-tag global goes away in PR 3.
- The data-entry repo ships `rela-desktop` and a `rela-server` with UI: `main` calls
`relaserver.Main(ctx, os.Args, relaserver.WithUI(dataentry.Build))`.
- `internal/docscapture` renders SPA screenshots for docs, so it moves with the SPA in phase 6;
`rela-docs` drops its capture subcommand then, and the data-entry repo gains it.
Until then it keeps importing `internal/dataentry`.
- `frontend/` moves with the SPA; `pkg/apiwire/v1` remains the source of the TypeScript types.

## Context

See the linked research: the data-entry module imports 28 rela internal packages
today, almost all from `cmd/rela-desktop`, whose project wiring repeats
rela-server's.

## Consequences

- Four stacked PRs: (1) `pkg/apiwire/v1` move plus the API snapshot; (2) `pkg/uihost` and
`pkg/uihost/uiconf`, httpapi and dataentry switched, with `httpapi.UIHost`, `UI`
and `APIRoute` kept as aliases of the `uihost` types so rela-server builds
unchanged; (3) `pkg/relaapp` and `pkg/relaserver`, mains switched; (4) an
arch-lint rule and archguard test that pin the data-entry module to `pkg/**`.
- httpapi imports `pkg/uihost` (rela internals may depend on `pkg`; `pkg` may depend on internals;
the data-entry module may not depend on internals).
- New coverage floors for each `pkg` package.
- Phase 6 does the go.work module split in-repo, then the repository extraction.

## Threat model

| Threat | Mitigation |
| --- | --- |
| A consumer builds an app without identity binding or with an allow-all reader. | The facade exposes no collaborator; binding and readers are wired inside `relaapp`; an archguard test forbids collaborator types in `pkg` signatures. |
| A UI-registered route runs without identity. | UI API routes mount on rela's `/api/` mux behind the same chain as `/api/v1`; `TestRouter_UIAPIRouteRefusedWithoutIdentity` pins the refusal. UI asset routes (`/static/`, `/_custom/`) are outside the JWT gate and ACL and serve no entity data; see Security boundary. |
| Ungated commands or the local fallback principal reach a networked server. | Both exist only on `OpenLocal`, which takes no network identity settings; `relaserver` never calls it (archguard). |
| Host settings expose secrets over HTTP. | Settings live on `LocalProject` only, return no secret values, and rela mounts no route for them. |
| UI writes bypass `settings.edit`. | Writes go through the `Host.Edit` closures rela builds; the UI gets no store. |
| The UI reads `.rela/` through `Host.Files`. | `Files` is rooted at the UI asset directories; traversal and symlink tests. |
| Notifications leak hidden entities. | Rules run as the bound principal over the visibility reader inside rela. |
| A public error writer leaks internals. | UI 500s go through `Host.InternalError`, which logs the cause and sends a fixed message. `WriteJSONError` and `WriteV1Error` write only the text the caller passes. |
| Schema DTO discloses data. | It carries metamodel names only, already served by `/api/v1/_schema`. |
| Alias drift changes the public API unnoticed. | The `pkg` API snapshot test fails on any change. |
| A `Mount` handler or stored context reads data through `Host.API` or `Host.Watch`. | Both refuse a context without a fresh `/api/` edge mark; see the amendment. |
| A long-lived `Host.Watch` keeps a revoked role or an expired credential. | Each round resolves identity again; the watch ends at credential expiry. |

## Amendment: pkg/relaapp as built (TKT-DG68Y7I)

The local half of PR 3 differs from the plan above in these ways:

- There is no `relaapp.Open` yet. Only `OpenLocal` exists; rela-server keeps `pkg/relaserver`.
- `Keychain` stores strings (`Get`, `Set`, `Delete`), not bytes, because the OS keychain stores strings.
- `NoticeSink` has two methods, `Notify` and `Badge`, so the desktop can keep its dock badge.
- Three subpackages were added: `document` (the `.rela` document and its database import and export), `gitclone` (clone and the GitHub device flow) and `localdir` (finding and creating folder projects). They keep the desktop off rela internals.
- Notices run through the visibility gate (`appbuild.GatedGraphQuery`) as the bound desktop principal, so a hidden row gives no notice.
- `LocalProject.UIConfig` replaces the planned quick-entry accessor, because the quick-entry parser lives in `internal/dataentry/uiconfig`, which the desktop may import.
- The document operations take no `Keychain`; they touch no secrets.
- `gitclone.Clone` takes a ctx it does not use yet, because go-git's `Clone` takes none.
- The desktop keeps the old preferences field for the GitHub token as a read-only legacy field. It moves the token to the keychain once and then clears it.
- A project that needs setup is closed after the check, and reopened for `WriteSetup`.
- `SettingsView` and `Connection` are aliases of internal types, so the public API names an internal type. The pkg API snapshot pins its fields.
- The internal code lives in `internal/localproject`. Only `pkg/relaapp/**` may import it (archguard).

## Amendment: rela-deck and a second UI (2026-12-07)

This amendment names the UI repository and plans for two UIs that run side by
side. It replaces the "Placement after the split" section where the two differ.

- The data-entry module moves to its own repository, **rela-deck**. It takes
the SPA (`frontend/`, `rela-components`), `internal/dataentry`,
`cmd/rela-desktop`, `e2e/`, `internal/docscapture` and every UI ticket. The UI
tickets move to rela-deck's own tickets project.
- The server binary with the UI is renamed to `rela-deck`. The desktop app
becomes Rela Deck. rela keeps shipping a headless `rela-server`.
- A second UI, **rela-sail**, will follow in its own repository. It is
built on Halyard, a server-driven UI protocol. Deck stays the production UI
until Sail can replace it, so both must work against the same rela.
- rela keeps `pkg/`, OpenAPI, `pkg/apiwire/v1` and `rela-client`. It
publishes `rela-client` as an npm package for any UI or custom app.

Rules that follow from having two UIs:

- `pkg/uihost` stays UI-neutral. The appearance fields of `Host` are
optional parts of a UI, not its core. A server-driven UI renders through
`Host.API` and `Host.Watch`; no new Host capability may assume a browser SPA.
- `data-entry.yaml` splits into shared meaning and per-UI presentation.
rela owns lists, views, forms, actions and the sidebar, which both UIs read
through the API. Each UI owns a namespaced section (`deck:`, `sail:`) and
registers its validators through `uiconf.RegisterUIValidator`. A UI ignores the
other UI's section.
- rela keeps an API conformance suite (ACL, visibility, live events) that
does not need a UI. Deck's e2e suite leaves with Deck.
- A rela PR that changes `pkg/` or OpenAPI builds every downstream UI
repository in CI.
- One rela-server mounts one UI. Users try Sail next to Deck by running
both binaries against one postgres tenant. Mounting several UIs in one process
waits until Sail needs it.

Order of work: free the UI module's tests from rela internals, so the archguard
test pins the whole module to `pkg/`; split `data-entry.yaml`; make
`rela-server` headless and add the `rela-deck` binary; extract the module with
its history; add the API conformance suite. A nested Go module inside the rela
repo was considered and dropped: rela cannot import a module that requires rela,
so the UI binaries, the release pipeline and CI would move twice.

## Amendment: the rela-sail surface (2026-12-09)

The Halyard UI moves out of rela into **rela-sail** before it lands, so rela
keeps no Halyard UI code. rela-sail imports rela only through `pkg/`:
`relaserver.Main` with `WithUI`, `uihost`, `uiconf` and `apiwire/v1`. Three
of its packages named rela internals; `pkg/` now covers them.

- `uiconf` gains data aliases of `dataentryconfig` for the config shapes a UI
reads from `/api/v1/_config` and builds in tests: `NavigationEntry`,
`AppPages`, `Space`, `ListGroupBy`, `ListGroup`, `Form`, `FormField`,
`ChannelPresentation`, `PageTabScope` and `DashboardRef`, and the constants
`NavOpenPage`, `NavOpenFlyout`, `NavWeightMain`, `BucketsRelative`, `BucketsRelativeWeeks`
and `DefaultDashboard`. `apiwire/v1.Config` already names these types in its
fields, so the aliases add names, not data.
- `uihost.HalyardPath` (`/api/halyard`) is the path where a Halyard UI mounts
its API. rela names it in two places: requests under it carry the audit tool
`halyard`, and the native-client exemption of the same-origin check applies
only there. rela and the UI now read one constant, so they cannot drift.
- A UI checks its own `ui.<name>:` block with `uiconf.RegisterUI`, called once
from an init function. rela-sail registers `sail` once it has such a block, and does not link
Deck's `ui.deck` check; rela keeps such a block and warns that it is not checked,
as the 2026-12-07 amendment allows.
- The UI's tests use neither `internal/mermaid` nor `internal/httpapi`: a flow
diagram is a literal `stateDiagram-v2` string, as `/api/v1/_flows/runs/{id}`
sends it, and the path test compares with `uihost.HalyardPath`.

The httpapi tests that drove the Halyard UI over a real router
(`halyardui_*_test.go`) move to rela-sail with the UI. They test the UI, and
rela's own behaviour behind them (identity edge, loopback, live watch) keeps
its httpapi tests.

### Threat model

The trust model is unchanged: rela-sail is linked in and trusted, identity
and the ACL stay in rela, and the UI reads data only through `Host.API` and
`Host.Watch`.

| Threat | Mitigation |
| --- | --- |
| A new alias gives the UI a store, reader or ACL. | The aliases are config structs with exported fields and no methods that reach a store; the archguard surface test forbids collaborator types in `pkg` signatures, and the API snapshot pins every field. |
| The UI reads configuration it may not see. | The configuration is not a secret (AGENTS.md); the same shapes are already served by `/api/v1/_config`. Data stays behind the ACL. |
| A UI widens the native-client exemption by choosing its own path. | `HalyardPath` is a constant rela reads, and the exemption applies only under it; a UI that mounts elsewhere gets the full same-origin check. The exemption still needs the dev user on a loopback bind and a request without browser signals. |
| A UI mounts outside `/api/halyard/` and its writes are logged as `data-entry`. | Attribution only; the ACL decision does not depend on the tool. |
| A UI registers a validator that accepts a bad file. | The validator sees only its own `ui.<name>:` block; rela's own checks of the shared sections run regardless. |
| Alias drift changes the public API unnoticed. | The pkg API snapshot fails on any change. |
