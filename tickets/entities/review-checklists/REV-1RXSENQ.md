---
id: REV-1RXSENQ
type: review-checklist
title: 'Review: Push date comparisons against today() and now() down to the store'
started: "2026-12-05"
completed: "2026-12-05"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Automated Checks

- [x] All tests pass (`just test`)
- [x] Lint clean (`just lint`)
- [x] Comment lint gate clean (`just comment-lint`)
- [x] Coverage maintained (`just coverage-check`)

go test ./... passes (MCP tools golden regenerated for the new filter
description). golangci-lint clean on changed packages with default, postgres and
sqlite tags; arch-lint, comment-lint, commentbody clean. Postgres 17 and sqlite
conformance and differentials pass. Local coverage-check: two unrelated
environment failures (rela-desktop needs a built SPA; sqlitestore hit the 10m
limit under parallel coverage load but passes alone in 55s); CI checks the
floors.

## Code Review

- [x] Run `/code-review` command (invokes cranky-code-reviewer agent)
- [x] All critical review-responses addressed
- [x] All significant review-responses addressed
- [x] Self-reviewed the diff for unrelated changes

**Review Responses:** design: RR-6STM1C2, RR-AH335KR, RR-CBKWXF8, RR-RSORXA3,
RR-SI7B57D, RR-3BZP73V. code: RR-PLQVYJM, RR-B95EKF2, RR-LJXKOQ4, RR-WWYVHLI,
RR-RPXUFKU, RR-6O7WNH6, RR-ZX74L50, RR-LEGXYYB. Security review
(rela-security-reviewer): no findings.

## Acceptance Verification

- [x] Each acceptance criterion tested (reference planning checklist)
- [x] Test evidence documented in implementation checklist

**Acceptance Status:**
1. PASS: date comparisons lower; real `rela mcp` list_entities answered overdue / today / > now() / ~= today() correctly.
2. PASS: random differentials (queryplan, storetest graphdiff) and list_entities ACL comparison on memory, sqlite, postgres.
3. PASS: TestLowerCondition_DateDeclines.
4. PASS: TestStoreDatesCanonically and manual create with an offset timestamp.
5. PASS: TestCanonicalizeDates.

## Documentation (enhancements only)

- [x] Docs-checklist created and linked via `has-docs`
- [x] User-facing documentation updated
- [x] Docs-checklist marked as done

**Docs Checklist:** DOCS-NKSTF8W

## Final Checks

- [x] Commit message explains the why, not just what
- [x] No TODOs or FIXMEs left unaddressed
- [x] Ready for another developer to use

## Pull Request

- [x] Run `/pr` command to create PR and monitor CI
