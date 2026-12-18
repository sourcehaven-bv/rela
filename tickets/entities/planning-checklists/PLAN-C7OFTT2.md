---
id: PLAN-C7OFTT2
type: planning-checklist
title: 'Planning: Extract the rela-deck repository with history'
started: "2026-12-11"
completed: "2026-12-11"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Understanding

- [x] Problem/requirements clearly understood
- [x] Scope defined (what's in/out documented below)
- [x] Acceptance criteria documented with specific test scenarios

**Scope:** In: step 1 (TKT-HYOX0GZ, done), step 2 (create
sourcehaven-bv/rela-deck with git filter-repo), step 3 (remove the UI code, UI
tickets, UI e2e and UI CI and release jobs from rela). Out: TKT-HUXE4MX (rela
PRs build rela-deck), TKT-Z2CRDPM (npm publish; rela-deck does not use
rela-client), changes in repositories that consume rela release archives,
owner-held secrets.

**Acceptance Criteria:**
1. rela-deck CI is green on develop: Test, Build (all backends), Lint,
Frontend, E2E, Rela Tickets.
2. rela-deck's release workflow builds rela-deck, rela-deck-postgres,
rela-deck-sqlite, rela-deck-docs and the desktop app (checked on a tag).
3. rela has no internal/dataentry, cmd/rela-deck, cmd/rela-desktop,
internal/docscapture, e2e/ or frontend/ (rela-client moves to
clients/rela-client), and no UI-only tickets. Shared tickets stay in rela.
4. rela CI passes without the SPA build and UI E2E suite. The original
plan removed both job names. Branch protection requires Frontend, so that job
now checks the standalone client and server-side contract fixtures. The SPA
build and UI E2E tests run in rela-deck.

## Research

- [x] ~~For larger features: run `/research` to create a structured research doc~~ (N/A: the approach is fixed by DEC-QN21QLD; design notes cover the options)
- [x] Searched for existing libraries that solve this problem
- [x] Checked codebase for similar patterns or reusable code
- [x] ~~Looked for reference implementations in other projects~~ (N/A: git filter-repo is the standard tool)
- [x] Reviewed relevant rela concepts for prior art

**Research Doc:** N/A

**Existing Solutions:** git filter-repo with `--paths-from-file`, built from the
current paths plus every earlier name from `git log -M --diff-filter=R`. Go
`tool` directives build the pinned rela CLI and the comment-body checker.

## Approach

- [x] Technical approach chosen and documented
- [x] Approach builds on existing patterns (not reinventing)
- [x] Alternatives considered (document why rejected)
- [x] Dependencies identified (packages, APIs, types)

**Technical Approach:** Three steps, each its own change. Step 1 gave rela-docs
a pkg seam (pkg/reladocs, pkg/doccapture). Step 2 copies the UI paths with
history and adds rela-deck's own module, CI, release and tickets project. Tests
in rela-deck read shared fixtures from the pinned rela module (RELA_DIR, from
`go list -m`). Step 3 deletes the UI from rela and gives every fixture that rela
Go tests read from frontend/ a home in rela testdata.

Alternative rejected: a git submodule or vendored copy (no independent releases,
history not kept).

**Files to modify:** Step 3: the UI directories; cmd/rela-docs; internal/httpapi
golden fixture and frontend-reading tests; internal/dataentryconfig and
internal/entity frontend-reading tests; cmd/gen-icons; internal/archguard UI
tests; .github/workflows (ci, release, staging-build), .goreleaser.yaml,
justfile, .go-arch-lint.yml, .testcoverage.yml, dependabot.yml, AGENTS.md, the
UI tickets.

## Security Considerations

- [x] Input sources identified (user input, config, external APIs)
- [x] Input validation approach defined (allowlist preferred over blocklist)
- [x] Security-sensitive operations identified (file access, auth, crypto)
- [x] Error handling doesn't leak sensitive information

**Input Sources & Validation:** The server API stays in rela with its existing
authorization checks. This split adds no API input. The UI host moves to
rela-deck and needs its own integration checks against the pinned API.

**Security-Sensitive Operations:** rela-deck workflows: Dependabot auto-merge
pinned to the approved head commit; staging builds only for same-repository PRs;
the pin-bump bot uses the existing GitHub App token. Release secrets stay
owner-held.

## Test Plan

- [x] Test scenarios documented for each acceptance criterion
- [x] Edge cases identified and documented
- [x] Negative test cases defined (invalid input, error conditions)
- [x] Integration test approach defined (not just unit tests)

**Test Scenarios:**
1. rela-deck CI on develop (all jobs).
2. rela-deck release dry run (goreleaser snapshot) before the first tag.
3. `git ls-files` in rela shows none of the UI paths; ticket gates pass.
4. rela CI on the step-3 PR.

**Edge Cases:** Renamed files (internal/dataentry was the old name of
internal/httpapi): the path list keeps only earlier names of moved files.
Tickets shared between UI and non-UI concepts stay in rela.

**Negative Tests:** rela-docs without a UI refuses screenshot{}
(TestBuild_ScreenshotNoUILinked_FailsLoud).

## Risk Assessment

- [x] Technical risks assessed with mitigations
- [x] Security risks assessed (see Security Considerations)
- [x] Effort estimated (xs/s/m/l/xl)

**Risks:** Consumers of rela archives lose rela-deck binaries after step 3; they
switch to rela-deck's archives in the same rollout. Fixture drift between the
repos; mitigated by keeping each shared fixture in rela and reading it from the
pin. Effort: l.

## Documentation Planning

- [x] User-facing docs identified (skip if internal refactor)
- [x] ~~Docs-checklist will be created when entering implementation~~ (N/A: chore)

**Documentation Impact:**
- [x] AGENTS.md - New patterns or conventions
- [x] README.md - Project-level changes

## Design Review

- [x] Run `/design-review` before starting implementation
- [x] All critical/significant findings addressed in plan

**Design Review Findings:** RR-LGHNWTI, RR-HK349TS, RR-EJEHA2K (filed under
TKT-HYOX0GZ, step 1), plus the step-2 and step-3 findings in this plan:
rename-aware path list, fixtures read across repos, regenerated lockfile.
