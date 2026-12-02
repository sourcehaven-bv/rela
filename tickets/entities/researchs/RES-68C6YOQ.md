---
id: RES-68C6YOQ
type: research
title: Public Go surface for the data-entry module
summary: 'Option B: pkg/apiwire/v1, pkg/uihost, pkg/uihost/uiconf, pkg/relaapp, pkg/relaserver'
status: done
---

## Problem

The data-entry SPA, its Go shell (`internal/dataentry`,
`internal/dataentry/uiconfig`) and the desktop app (`cmd/rela-desktop`) move to
their own repository. Code in another Go module cannot import `internal/...` of
rela. Rela must offer a public Go surface under `pkg/` that is small, stable and
keeps the security rules (identity bound at the edge, read paths gated, writes
through the entity manager) inside rela.

## Context

Imports of rela internals today (non-test and test):

| Consumer | rela packages imported |
| --- | --- |
| `internal/dataentry` | `httpapi` (UIHost, UI, APIRoute, Schema, ProjectAssets, Appearance*, WriteJSON, WriteJSONError, WriteV1Error, MaxUserLogoBytes, LogoExtForMime, LogoContentType, AppEntryContentType, Err*, Headless, HeadlessRoot, RouterOption, WithUI), `dataentryconfig` (Config, AppConfig, AccountConfig, PaletteConfig, UserDefaults, DefaultOverride, ThemeManifest, ValidateThemeManifest, ValidAccountLink, ValidContactEmail, Max* limits, ConfigFile), `apiwire/v1` (Config, AppConfig, AppAbout, QuickEntry), `metamodel` (Metamodel, PropertyDef: settings type list), `acl` (PermSettingsEdit constant), `project` (CustomDir constant). Tests add `rootfs`. |
| `internal/dataentry/uiconfig` | `dataentryconfig` (Config, UISection, RegisterUIValidator, UIValidator, UnknownKeysIn, UnknownKeysInList, ValidAccountLink). |
| `cmd/rela-desktop` | `appbuild`, `apiwire/v1` (via dataentry types), `fsimport`, `httpapi`, `dataentry`, `dataentrywire`, `dataentry/uiconfig`, `acl`, `ai`, `audit`, `cmdexec`, `config`, `desktopnotify`, `entity`, `fsimport`, `git`, `hostconfig`, `mail`, `metamodel`, `principal`, `project`, `scheduler`, `script`, `secrets`, `state`, `storage`, `store`, `tokenstore` (+ `memstore`, `tokenstoretest` in tests). |

Who wires the UI into a server today:

- `cmd/rela-server` (`main.go` CheckEmbeddedSPA, `serve.go` and `tenantmode.go` `dataentry.RouterOptions`, tenant `StaticShell`/`LoadShellBoot`, `EmbeddedBuildID` for the collab relay).
- `internal/docscapture` (docs screenshots through the SPA), used by `internal/docscli` (`rela-docs`).
- `cmd/rela-desktop` (`loadProject`).
- `internal/cli` has no UI import.

Package use outside desktop: `desktopnotify` is desktop-only. `hostconfig`,
`tokenstore`, `secrets`, `fsimport`, `git`, `cmdexec` are shared with
appbuild/cli and stay in rela.

The desktop builds a project in ~60 lines of wiring (`appbuild.New` with
options, `RequireSyncBackend`, `httpapi.NewApp` with 15 positional
collaborators, `dataentrywire.Services`, principal resolver, `IdentityBinder`,
`CardFigures`, scheduler and four workers). `rela-server` does the same with a
JWT gate, tenant mode and generations. Exposing those pieces one by one would
publish most of appbuild.

## Options

### A. Publish thin aliases of the internals (`pkg/rela` re-exports appbuild, httpapi, ...)

- Pro: fastest; no code moves.
- Con: the public surface becomes the whole internal graph; every internal refactor is a breaking
change; a consumer can assemble an `httpapi.App` without the identity binder or
with an allow-all reader, so the security invariants stop being rela's to keep.
- Effort: S. Rejected.

### B. Three small packages plus a facade (recommended)

- `pkg/apiwire/v1`: the JSON wire DTOs, moved verbatim (already the HTTP contract).
- `pkg/uihost`: the UI seam (`UI`, `Host`, `APIRoute`, appearance reads/writes, a schema snapshot
DTO, JSON/error writers, limits and errors) and `pkg/uihost/uiconf`: the
data-entry.yaml data types and validators the UI owns keys of.
- `pkg/relaapp`: opens a project and returns an opaque `*Project` that serves the full API with an
optional UI, runs the background workers, and closes. All composition (appbuild,
httpapi, dataentrywire, identity binder, ACL, visibility) stays behind it.
- `pkg/relaserver`: the rela-server command as a function, `Main(args, ...Option)`, with a `WithUI`
option, so the UI-enabled server in the data-entry repo is a three-line main.
- Pro: the surface is what the consumer needs and nothing else; security wiring cannot be bypassed;
consumer-side interfaces stay small; the internals stay free to change.
- Con: some data types are aliases of internal types in phase 5 (see the decision); the facade must
carry desktop needs as options.
- Effort: L, split over four stacked PRs.

### C. Move the UI back to "talk HTTP only" (desktop starts a rela-server subprocess)

- Pro: no Go surface at all.
- Con: the desktop loses in-process projects, the Wails asset server and sqlite document mode; two
processes to ship and lock; the UI still needs the shell config types.
- Effort: XL. Rejected for now; option B does not prevent it later.

## Recommendation

Option B. Details, the stability policy, the server placement and the threat
model are in the linked decision.
