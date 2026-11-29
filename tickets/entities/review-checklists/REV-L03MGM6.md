---
id: REV-L03MGM6
type: review-checklist
title: 'Review: TestGoldenParity pile routes fail with -tags postgres'
started: "2026-11-29"
completed: "2026-11-29"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Automated Checks

- [x] All tests pass (`just test`)
- [x] Lint clean (`just lint`)
- [x] Comment lint gate clean (`just comment-lint`)
- [x] Coverage maintained (`just coverage-check`)

`internal/appbuild/...` and `internal/dataentry` pass on the default build and
with `-tags postgres`. `just coverage-check` ran the full suite: the only
failure was `cmd/rela-desktop` `TestChromeStyle_TargetsShippedClasses` ("no
stylesheets in the embedded SPA"), which needs a built frontend this worktree
does not have; this change does not touch it. golangci-lint, arch-lint,
plimsoll, comment-lint and tagged-tests are clean.

## Code Review

- [x] Run `/code-review` command (invokes cranky-code-reviewer agent)
- [x] All critical review-responses addressed
- [x] All significant review-responses addressed
- [x] Self-reviewed the diff for unrelated changes

**Review Responses:** RR-XRHLWRQ (minor, addressed), RR-X3J1QH0 (nit, deferred),
RR-BRJ18Y1 (nit, addressed), RR-I51VV2C (nit, wont-fix), RR-YR5QPQS (nit,
wont-fix). No critical or significant findings.

## Acceptance Verification

- [x] Each acceptance criterion tested (reference planning checklist)
- [x] Test evidence documented in implementation checklist

**Acceptance Status:** PASS: TestGoldenParity passes with and without `-tags
postgres` and no golden file changed (IMPL-CZROWAJ).

## Documentation (enhancements only)

- [x] ~~Docs-checklist created and linked via `has-docs`~~ (N/A: bug fix)
- [x] ~~User-facing documentation updated~~ (N/A: test fixture only)
- [x] ~~Docs-checklist marked as done~~ (N/A: bug fix)

## Final Checks

- [x] Commit message explains the why, not just what
- [x] No TODOs or FIXMEs left unaddressed
- [x] Ready for another developer to use

## Pull Request

- [x] Run `/pr` command to create PR and monitor CI
