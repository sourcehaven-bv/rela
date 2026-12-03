---
id: PLAN-HEKL9TU
type: planning-checklist
title: 'Planning: Add pkg/relaapp for the desktop host'
started: "2026-12-01"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Understanding

- [x] Problem/requirements clearly understood
- [x] Scope defined (what's in/out documented below)
- [x] Acceptance criteria documented with specific test scenarios

**Scope:**
In: pkg/relaapp (OpenLocal, LocalProject, Settings, Notices), pkg/relaapp/document, pkg/relaapp/gitclone, pkg/relaapp/localdir, internal/localproject, thin cmd/rela-desktop. Out: relaapp.Open (networked), the go.work module split, arch-lint rule for pkg-only imports (PR 4).

**Acceptance Criteria:**
1. cmd/rela-desktop non-test code imports only pkg/** and internal/dataentry/** (go list check).
2. A request through httptest.NewServer to the OpenLocal handler gets 403.
3. Close waits for workers and in-flight requests; later calls return ErrClosed (race test).
4. A hidden row under a real ACL yields no notice.
5. Desktop builds and behaves as before (manual run, existing tests moved).

## Research

- [x] For larger features: run `/research` to create a structured research doc
- [x] Searched for existing libraries that solve this problem
- [x] Checked codebase for similar patterns or reusable code
- [x] ~~Looked for reference implementations in other projects~~ (N/A: internal facade refactor)
- [x] Reviewed relevant rela concepts for prior art

**Research Doc:** RES-68C6YOQ, DEC-QN21QLD

**Existing Solutions:**
pkg/relaserver (PR 3a) is the sibling pattern; appbuild.IdentityBinder and the visibility readers are reused.
<!-- Document what you found:
- Libraries considered (with pros/cons, why chosen or rejected)
- Similar patterns in codebase (file:line references)
- Reference implementations that inspired the approach
- Relevant concepts from rela-docs or rela-issues-and-design-tickets
-->

## Approach

- [x] Technical approach chosen and documented
- [x] Approach builds on existing patterns (not reinventing)
- [x] Alternatives considered (document why rejected)
- [x] Dependencies identified (packages, APIs, types)

**Technical Approach:**
# Part 3b design: pkg/relaapp (OpenLocal, LocalProject, Settings, Notices), pkg/relaapp/document, thin rela-desktop

Stacks on 3a (pkg/relaserver). Decision: tickets/entities/decisions/DEC-QN21QLD.md.
Goal: cmd/rela-desktop non-test code imports only pkg/**, internal/dataentry/** (its own module), stdlib, third-party.

## Layout
- `internal/localproject` (new, rela side): code moved verbatim out of cmd/rela-desktop:
  discovery (discoverProject, isRelaProject, scanForRelaProjects, InitProject), documents
  (document_sqlite.go, database ops, *_other.go stubs by `sqlite` tag), keychain secrets + desktopHost +
  keychain tokens (hostconfig.go, tokens.go), setup config generation (generateDataEntryConfig), the
  notifier loop (projectNotifier), the settings backend (target/Load/SetSecret/... minus Wails).
  Their tests move with them.
- `pkg/relaapp` (facade, DTOs only):
  ```go
  func PrepareProcess() error          // refuse RELA_RUN_AS, apply host command env; once at startup
  type Keychain interface { Get(service, user string) (string, error); Set(service, user, secret string) error; Delete(service, user string) error }
  type LocalOption func(*localOptions)
  func WithKeychain(kc Keychain) LocalOption       // nil -> OpenLocal error
  func OpenLocal(ctx context.Context, path string, opts ...LocalOption) (*LocalProject, error) // "" -> error
  type LocalProject struct{ /* unexported */ }
  func (*LocalProject) Root() string; Name() string; Opened() string  // Opened: the .rela file for a document
  func (*LocalProject) NeedsSetup() bool
  func (*LocalProject) Schema() uihost.SchemaSummary
  func (*LocalProject) WriteSetup(ctx context.Context, appName string) error // writes data-entry.yaml (file or document); caller reopens
  func (*LocalProject) Handler(ui uihost.Builder) (http.Handler, error)    // nil ui -> error; ErrNeedsSetup before setup
  func (*LocalProject) UIConfig() *uiconf.Config                           // current data-entry.yaml (quick entry)
  func (*LocalProject) LoadConfig(ctx context.Context, name string) ([]byte, error) // menu spaces
  func (*LocalProject) Start(ctx context.Context) (<-chan struct{}, error)  // scheduler (bound by appbuild.IdentityBinder), leases, realtime, flows, channel follower
  func (*LocalProject) Notices(ctx context.Context, sink NoticeSink) error  // desktop.yaml rules; runs until ctx ends
  type NoticeSink interface { Notify(Notice); Badge(count int) }
  type Notice struct { Rule, EntityID, EntityType, Title, Body string }
  func (*LocalProject) Settings() (*Settings, error)                          // needs WithKeychain
  func (*LocalProject) Close() error
  type Settings struct{ /* unexported */ }
  func (*Settings) View(ctx) SettingsView; SetSecret(ctx, name, value) error; DeleteSecret(ctx, name) error
  func (*Settings) TrustSecrets(ctx) error; SetToken(ctx, name, input) error; DeleteToken(ctx, name) error
  func (*Settings) SaveFile(ctx, name, content string) (reopen bool, err error) // reopen: mail.yaml changed
  type SettingsView struct { Secrets, FileSecrets []string; AI, Mail string; Untrusted bool; Connections []Connection; ConnectionsError string }
  type Connection struct { Name, State string }
  func IsProject(dir string) bool; func FindProjects(root string) []string; func InitProject(dir string) error
  func CommandEnv() []string                       // cmdexec.Environ for reveal-in-Finder
  ```
- `pkg/relaapp/document`: `IsDocument(path) bool`, `Name(path) string`, `Supported() bool`,
  `Create(ctx, templateDir, dest) error`, `ImportConfig / ExportConfig / ImportData / ExportData(ctx, opened, dir) (Report, error)`
  on a closed project (caller releases it first; the exclusive sqlite lock refuses a second handle),
  `Report{Summary string; Problems []string}`.
- `pkg/relaapp/gitclone`: `ValidURL`, `RepoName`, `Clone(ctx, Options{URL, BaseDir, Token}) (dir string, err error)`
  (BaseDir containment as today), GitHub device flow `StartDeviceFlow(ctx, clientID) (DeviceCode, error)`,
  `WaitDeviceFlow(ctx, clientID, DeviceCode) (token string, err error)`, `ErrAccessDenied`, `ErrExpiredToken`.
- cmd/rela-desktop keeps Wails: windows, menus, dialogs, notifications/badge delivery, registry, preferences,
  welcome page, settings window (pins a window to a project, asks confirm before TrustSecrets), downloads.
  Its loadedProject holds *relaapp.LocalProject instead of *httpapi.App + *appbuild.Services.

## Identity and ACL (unchanged behaviour)
OpenLocal builds services with acl.NopACL{} and background automation jobs, the desktop principal resolver
(`$RELA_DATAENTRY_USER`, else principal.SystemUser()/tool desktop), UngatedCommandAuthorizer, and no network
identity source; none of these are options. Start binds via appbuild.IdentityBinder. relaserver never calls
OpenLocal (archguard test TestRelaserverNeverOpensLocal). Notices evaluate over the raw store as today; with
NopACL the desktop principal sees every row, so this equals the visibility reader. Settings never return a
secret or token value (names and states only); rela mounts no route for them.

## Deviations from DEC-QN21QLD
- relaapp.Open/Project (networked) deferred: relaserver is the networked host, and no consumer needs Open
  until phase 6; adding it now is dead API.
- Keychain is over strings (go-keyring's shape), not byte blobs.
- Notices takes a two-method sink (notice + badge) instead of func(Notice).
- Added pkg/relaapp/gitclone (clone + device flow) and project helpers; the DEC did not list the welcome flow.

## Threat model
| Threat | Mitigation |
| --- | --- |
| Local fallback principal / ungated commands reach a network server | Only OpenLocal wires them; relaserver never calls it (archguard); OpenLocal takes no JWT/header/tenant options. |
| Settings leak secrets to a page | DTOs carry names and states only; the window pinning and native confirm stay in the desktop. |
| A copied document reads another document's keychain secrets | keychainSecrets place check moves verbatim with its tests. |
| Clone escapes the chosen base dir | git.CloneOptions.BaseDir containment unchanged; gitclone passes it through. |
| Facade hands out collaborators | No getter returns store/acl/reader/manager/app; PR 4 archguard forbids such types in pkg signatures. |
| Notifications leak hidden entities | Desktop runs with NopACL; documented; rule evaluation stays in rela. |
| Document import/export with the project open corrupts the db | Ops take the exclusive lock themselves (sqlite Open refuses a second handle); desktop releases first as today. |

## Design review outcome (binding; supersedes conflicting text above)
Review responses are in tickets (TKT-DG68Y7I has-review-response). Apply all of these:
1. LocalProject owns an internal cancel ctx. `Start(ctx) error` and `Stop()` (restartable; registry pauses at zero windows), `Notices(ctx, sink) error` derive from it. `Close()` cancels, waits for all goroutines, drains in-flight HTTP (bounded), then closes services; idempotent; later calls return `ErrClosed`.
2. `Handler(ui)` builds once, returns the same handler; counts in-flight requests; 503 after Close begins.
3. Runtime guard: the handler refuses (403) any request whose ctx has `http.LocalAddrContextKey` (net/http server). Test with httptest.NewServer. Confirm Wails asset server does not set it.
4. Setup state: Handler/Start/Notices return `ErrNeedsSetup`; `WriteSetup` writes through the held handle, then the object is spent (`ErrClosed`); caller reopens.
5. Settings: methods return ErrClosed after parent close. `SaveFile(ctx, SettingsFile, content) (reopen bool, err)` with a typed `SettingsFile` enum; reject others; writes stay under .rela.
6. Notices read through the visibility reader bound via appbuild.IdentityBinder (desktop principal). Test with a real ACL: hidden row gives no notice or badge.
7. `ErrInUse` wraps the store lock error (OpenLocal and document ops).
8. `QuickEntry() (accel string, ok bool)` replaces UIConfig; `Spaces(ctx) ([]Space, error)` replaces LoadConfig.
9. `PrepareProcess()` uses sync.Once; OpenLocal errors if it did not run.
10. Document ops take a Keychain; `opened` is `LocalProject.Opened()`.
11. Welcome helpers in `pkg/relaapp/localdir` (IsProject, FindProjects, InitProject).
12. OpenLocal canonicalises the path (Abs + EvalSymlinks) before deriving the keychain place; TrustSecrets acts only on that place; symlink test.
13. Keychain service name fixed inside rela; Keychain interface passes (service,user) chosen by rela only; document "must not log arguments".
14. gitclone: token stored/read via the injected Keychain (`WaitDeviceFlow(ctx, kc, clientID, code) error`, `HasToken`, `ClearToken`); Clone reads it; `Clone` returns `Result{Dir string; Projects []string}` with contained paths. Migrate prefs `github_token` into the keychain and remove the field.
15. Test that SettingsView JSON holds no seeded secret value.
16. archguard: only internal/localproject references EnvPrincipalResolver / UngatedCommandAuthorizer outside their own packages and existing allowlisted callers; only pkg/relaapp/** imports internal/localproject; pkg/relaserver never references relaapp.
17. Desktop declares narrow consumer-side interfaces over LocalProject.
18. Amend DEC-QN21QLD body with the deviations (no Open yet, string keychain, two-method sink, gitclone and localdir, notices now through visibility reader as the DEC says).


**Files to modify:**
cmd/rela-desktop/*, new pkg/relaapp/**, new internal/localproject, internal/archguard, .go-arch-lint.yml, .archplan/config.json, tickets DEC-QN21QLD.

## Security Considerations

- [x] Input sources identified (user input, config, external APIs)
- [x] Input validation approach defined (allowlist preferred over blocklist)
- [x] Security-sensitive operations identified (file access, auth, crypto)
- [x] Error handling doesn't leak sensitive information

**Input Sources & Validation:**
Paths from the desktop (canonicalised), SettingsFile enum, clone URL (git.ValidURL, BaseDir containment), keychain values (opaque).

**Security-Sensitive Operations:**
Keychain read/write (place check, fixed service), local-trust handler (runtime network guard), token storage (keychain), document import/export (exclusive lock).

## Test Plan

- [x] Test scenarios documented for each acceptance criterion
- [x] Edge cases identified and documented
- [x] Negative test cases defined (invalid input, error conditions)
- [x] Integration test approach defined (not just unit tests)

**Test Scenarios:**
See acceptance criteria; Go tests in pkg/relaapp and internal/localproject, archguard tests, manual desktop run.

**Edge Cases:**
<!-- List specific edge cases and expected behavior. Consider:
- Empty/null/missing values
- Boundary values (0, -1, MAX_INT)
- Special characters, unicode, null bytes
- Concurrent access
- Resource exhaustion
-->

**Negative Tests:**
Network request to local handler: 403. OpenLocal without PrepareProcess: error. Unknown SettingsFile: error. Second open of a document: ErrInUse. Calls after Close: ErrClosed.

## Risk Assessment

- [x] Technical risks assessed with mitigations
- [x] Security risks assessed (see Security Considerations)
- [x] Effort estimated (xs/s/m/l/xl)

**Risks:**
Large move may change desktop behaviour: move code verbatim with its tests, then wrap. Lifecycle races: race-named tests.

## Documentation Planning

For enhancements: identify what documentation needs updating.

- [x] User-facing docs identified (skip if internal refactor)
- [x] Docs-checklist will be created when entering implementation

**Documentation Impact:**
<!-- Which docs need updating? Check all that apply:
- [x] docs/metamodel.md - New metamodel features
- [x] docs/cli-reference.md - New/changed commands
- [x] docs/data-entry.md - UI changes
- [x] AGENTS.md - New patterns or conventions
- [x] README.md - Project-level changes
- [x] N/A - Internal change, no user-facing docs needed
-->

## Design Review

- [x] Run `/design-review` before starting implementation
- [x] All critical/significant findings addressed in plan

**Design Review Findings:** 26 review-responses linked to TKT-DG68Y7I (cranky + security design review); all addressed in the design except one wont-fix nit.
