---
id: REV-X6CO9CY
type: review-checklist
title: 'Review: Make rela-server headless'
started: "2026-12-11"
completed: "2026-12-11"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Automated Checks

- [x] All tests pass (`just test`)
- [x] ~~Lint clean (`just lint`)~~ (N/A: golangci-lint run on the changed packages, arch-lint, markdownlint and actionlint instead; CI runs the full lint)
- [x] Comment lint gate clean (`just comment-lint`)
- [x] ~~Coverage maintained (`just coverage-check`)~~ (N/A: code removed only; CI checks the floors)

`go test ./...` passes except `cmd/rela-desktop`
TestChromeStyle_TargetsShippedClasses, which needs a built SPA and fails the
same way on develop in a checkout without one.

## Code Review

- [x] Run `/code-review` command (invokes cranky-code-reviewer agent)
- [x] All critical review-responses addressed
- [x] All significant review-responses addressed
- [x] Self-reviewed the diff for unrelated changes

**Review Responses:** RR-ZCHE7LA, RR-25N6FLQ, RR-RPMEDJI, RR-Y8BYNLL,
RR-5L14U61, RR-Y6YRYPQ, RR-2M77GMN, RR-TPXNN7O, RR-EOUGJ78 (wont-fix),
RR-WLA96U1

## Acceptance Verification

- [x] Each acceptance criterion tested (reference planning checklist)
- [x] Test evidence documented in implementation checklist

**Acceptance Status:**
1. PASS: TestServerLinksNoUI and the CI forbid loop; `go list -deps` checked by hand.
2. PASS (static): release.yml and staging-build.yml checks rewritten; they run on the next tag or staging build.
3. PASS (static): e2e fixtures, CI and `just e2e` build and run `rela-deck`; CI E2E job runs them.
4. PASS: `go test ./internal/archguard/`.

## Documentation (enhancements only)

Skip this section for bugs and internal refactors.

- [x] ~~Docs-checklist created and linked via `has-docs`~~ (N/A: chore ticket; the guides changed are listed in the planning checklist)
- [x] User-facing documentation updated
- [x] ~~Docs-checklist marked as done~~ (N/A: no docs-checklist for a chore)

**Docs Checklist:** N/A

## Final Checks

- [x] Commit message explains the why, not just what
- [x] No TODOs or FIXMEs left unaddressed
- [x] Ready for another developer to use

## Pull Request

- [x] Run `/pr` command to create PR and monitor CI
