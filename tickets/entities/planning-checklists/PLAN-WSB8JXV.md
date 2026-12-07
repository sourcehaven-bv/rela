---
id: PLAN-WSB8JXV
type: planning-checklist
title: 'Planning: Headless rela-server by default and a rela-deck binary'
started: "2026-12-07"
completed: "2026-12-07"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Understanding

- [x] Problem/requirements clearly understood
- [x] Scope defined (what's in/out documented below)
- [x] Acceptance criteria documented with specific test scenarios

**Scope:**

In: `cmd/rela-deck` (rela-server's program with the web UI); release builds
`rela-deck`, `rela-deck-postgres`, `rela-deck-sqlite` in the archives that carry
the matching `rela-server`; the release SPA checks and CI dependency guards for
them; arch-lint and the UI-module archguard root; `just build-deck`; the
data-entry guide.

Out: changing `rela-server`. The production deployment roles run `rela-server`
with the UI, so it stays as it is until they switch; TKT-ZKO3QA8 makes it
headless afterwards. Out: e2e, the staging build and the desktop app, which keep
their current binaries.

**Acceptance Criteria:**
1. `rela-deck` builds for each backend tag and serves the UI exactly like `rela-server`. Test: `go build ./cmd/rela-deck` with no tag, `postgres` and `sqlite`; the program is `relaserver.Main` with the same options as `cmd/rela-server/ui.go`.
2. A release archive carries the three binaries and each embeds the SPA. Test: `goreleaser check`; the release job's "Verify packaged binaries embed the SPA" step lists them.
3. `rela-deck` links the backends like `rela-server` and links the UI module. Test: the CI dependency-guard step.
4. `cmd/rela-deck` is held to the UI-module boundary. Test: `TestUIModuleImportsOnlyPkg` covers `cmd/rela-deck`; `just arch-lint`.

## Research

- [x] ~~For larger features: run `/research`~~ (N/A: small packaging change)
- [x] ~~Searched for existing libraries~~ (N/A)
- [x] Checked codebase for similar patterns or reusable code
- [x] ~~Looked for reference implementations in other projects~~ (N/A)
- [x] Reviewed relevant rela concepts for prior art

**Research Doc:** N/A

**Existing Solutions:** `cmd/rela-server/ui.go` is the UI wiring to reuse; the
goreleaser `rela-server*` builds and the release SPA check are the patterns.

## Approach

- [x] Technical approach chosen and documented
- [x] Approach builds on existing patterns (not reinventing)
- [x] Alternatives considered (document why rejected)
- [x] Dependencies identified (packages, APIs, types)

**Technical Approach:** copy the UI options into `cmd/rela-deck/main.go`; add
three goreleaser builds and list them in the `default`, `postgres` and `sqlite`
archives; extend the release SPA check and the CI guards.

Alternatives rejected: make `rela-server` headless in the same change (removes
the UI from production on the next release); separate `rela-deck*` archives (a
deployment would need a second download; one archive keeps the switch to a
binary name).

**Files to modify:** `cmd/rela-deck/main.go` (new), `.goreleaser.yaml`,
`.github/workflows/{release,ci}.yml`, `.go-arch-lint.yml`,
`internal/archguard/uimodule_test.go`, `justfile`,
`docs-project/entities/guides/GUIDE-data-entry.md` and the generated
`docs/data-entry.md`.

## Security Considerations

- [x] Input sources identified (user input, config, external APIs)
- [x] Input validation approach defined (allowlist preferred over blocklist)
- [x] Security-sensitive operations identified (file access, auth, crypto)
- [x] Error handling doesn't leak sensitive information

**Input Sources & Validation:** the same flags and environment as `rela-server`,
parsed by `relaserver.Main`. No new input.

**Security-Sensitive Operations:** none new. Identity, ACL and the JWT gate are
in `relaserver`; `rela-deck` passes only UI options, as `rela-server` does. The
release still refuses a UI binary without the SPA.

## Test Plan

- [x] Test scenarios documented for each acceptance criterion
- [x] Edge cases identified and documented
- [x] Negative test cases defined (invalid input, error conditions)
- [x] Integration test approach defined (not just unit tests)

**Test Scenarios:** see the acceptance criteria.

**Edge Cases:** `rela-deck` built with `-tags headless` has no SPA;
`CheckEmbeddedSPA` makes it exit 1 at start, as `rela-server` without the SPA
does.

**Negative Tests:** the release SPA check fails a `rela-deck*` archive whose
binary lacks the SPA; the CI guard fails if `rela-deck` stops linking
`internal/dataentry`.

## Risk Assessment

- [x] Technical risks assessed with mitigations
- [x] Security risks assessed (see Security Considerations)
- [x] Effort estimated (xs/s/m/l/xl)

**Risks:** archives grow by one binary each (about the size of `rela-server`)
until `rela-server` drops the UI. A goreleaser mistake would only show at
release time, because CI does not run goreleaser on PRs; mitigated by
`goreleaser check` and a staging snapshot build on the PR. Effort: s.

## Documentation Planning

- [x] User-facing docs identified (skip if internal refactor)
- [x] Docs-checklist will be created when entering implementation

**Documentation Impact:** `GUIDE-data-entry` "Start the Server" now uses
`rela-deck` and tells operators to switch; the release notes repeat it.

## Design Review

- [x] Run `/design-review` before starting implementation
- [x] All critical/significant findings addressed in plan

**Design Review Findings:** the review found the production dependency on
`rela-server` with the UI, which split this ticket (TKT-ZKO3QA8). Further
findings are linked as review responses.
