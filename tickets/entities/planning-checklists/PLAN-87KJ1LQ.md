---
id: PLAN-87KJ1LQ
type: planning-checklist
title: 'Planning: Make rela-server headless'
started: "2026-12-11"
completed: "2026-12-11"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Understanding

- [x] Problem/requirements clearly understood
- [x] Scope defined (what's in/out documented below)
- [x] Acceptance criteria documented with specific test scenarios

**Scope:** In: `cmd/rela-server` links no UI; the `headless` build tag goes
(rela-server, internal/dataentry, justfile, CI, goreleaser); release and staging
checks require no SPA in every `rela-server*` and the SPA in every `rela-deck*`
and `rela-docs`; e2e, `just e2e`, `just dev`, seqtrace-e2e and reachability use
`rela-deck`; docs and release notes say so. The `rela-headless-*` archives ship
one more release, built without the tag. Out: removing the UI module from the
repository (TKT-K1ZZX93); removing the `rela-headless-*` archives (next
release).

**Acceptance Criteria:**
1. `go list -deps ./cmd/rela-server` on default, postgres and sqlite tags lists
no `internal/dataentry` package (CI "Architecture" forbid step).
2. The release fails if a `rela-server*` binary embeds the SPA, or a
`rela-deck*`/`rela-docs` binary lacks it (release.yml checks).
3. The e2e suite runs against `bin/rela-deck` and `bin/rela-deck-postgres`.
4. Archguard tests pass without the `headless` tag sets.

## Research

- [x] ~~For larger features: run `/research` to create a structured research doc~~ (N/A: the approach is set by DEC-QN21QLD and the ticket)
- [x] ~~Searched for existing libraries that solve this problem~~ (N/A: build configuration change)
- [x] Checked codebase for similar patterns or reusable code
- [x] ~~Looked for reference implementations in other projects~~ (N/A: build configuration change)
- [x] Reviewed relevant rela concepts for prior art

**Research Doc:** N/A

**Existing Solutions:** `cmd/rela-deck` (TKT-LD8K3KC) already serves the UI
through `serverui.Options`; `scripts/check-embedded-spa.sh absent` already
exists for the headless archives.

## Approach

- [x] Technical approach chosen and documented
- [x] Approach builds on existing patterns (not reinventing)
- [x] Alternatives considered (document why rejected)
- [x] Dependencies identified (packages, APIs, types)

**Technical Approach:** `cmd/rela-server/main` calls `relaserver.Main` with no
options. Delete `ui.go`, `ui_headless.go`,
`internal/dataentry/static_headless.go` and the `Headless` constant. Flip the
release checks. Point e2e and dev recipes at `rela-deck`. Gates checked: the
deployment picks `rela-deck-postgres` per archive and its pin is a release that
ships it; v26.12.1 and v26.12.2 shipped `rela-deck` and the deprecation log
line. Alternative rejected: keep the `headless` tag for dataentry. Nothing
builds with it once rela-server links no UI.

**Files to modify:** cmd/rela-server, internal/dataentry, internal/archguard,
.goreleaser.yaml, .github/workflows/{ci,release,staging-build}.yml, justfile,
e2e/tests, frontend/contract/globalSetup.ts, scripts, examples, docs-project
guides.

## Security Considerations

- [x] Input sources identified (user input, config, external APIs)
- [x] Input validation approach defined (allowlist preferred over blocklist)
- [x] Security-sensitive operations identified (file access, auth, crypto)
- [x] Error handling doesn't leak sensitive information

**Input Sources & Validation:** No new input. rela-server stops accepting
`ui.deck` checks and accepts the block with a warning, as TKT-HTMV6G1 defined
for a server without that UI.

**Security-Sensitive Operations:** None added. The attack surface of rela-server
shrinks: no SPA, no UI-only routes, no custom-app editor.

## Test Plan

- [x] Test scenarios documented for each acceptance criterion
- [x] Edge cases identified and documented
- [x] Negative test cases defined (invalid input, error conditions)
- [x] Integration test approach defined (not just unit tests)

**Test Scenarios:**
1. CI Architecture forbid step (criterion 1).
2. release.yml and staging-build.yml checks (criterion 2), exercised by the
next snapshot build.
3. CI E2E job (criterion 3).
4. `go test ./internal/archguard/` (criterion 4).

**Edge Cases:** A rollback to an older release: the deployment picks the binary
per archive, so an archive without `rela-deck-postgres` still starts
`rela-server-postgres` with its UI.

**Negative Tests:** `check-embedded-spa.sh absent` fails a binary that embeds
the SPA (`scripts/check-embedded-spa-test.sh`).

## Risk Assessment

- [x] Technical risks assessed with mitigations
- [x] Security risks assessed (see Security Considerations)
- [x] Effort estimated (xs/s/m/l/xl)

**Risks:** A deployment that still runs `rela-server` for the UI loses it on
upgrade. Mitigation: the ticket's gates, checked above, and the release note.
Effort: m.

## Documentation Planning

- [x] User-facing docs identified (skip if internal refactor)
- [x] Docs-checklist will be created when entering implementation

**Documentation Impact:** getting-started, data-entry, desktop, postgres-backend
and sqlite-backend guides; the release notes header in `.goreleaser.yaml`.

## Design Review

- [x] ~~Run `/design-review` before starting implementation~~ (N/A: removal with its design fixed by DEC-QN21QLD and the ticket's gates; reviewed in code review)
- [x] ~~All critical/significant findings addressed in plan~~ (N/A: no design review run)

**Design Review Findings:** N/A
