---
id: REV-OIU6DFR
type: review-checklist
title: 'Review: Run the remaining backend-agnostic tests on postgres'
started: "2026-12-15"
completed: "2026-12-15"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Automated Checks

- [x] All tests pass: `internal/appbuild`, `pkg/relaserver` and
`internal/archguard` on the default, sqlite and postgres builds. CI runs the
rest.
- [x] Lint clean: the two changed packages on the default, postgres, sqlite and
memorybackend builds. CI runs the rest.
- [x] Comment lint gate clean (`just comment-lint`)
- [x] ~~Coverage maintained~~ (N/A: test code only)

## Code Review

- [x] Code review by the cranky-code-reviewer agent
- [x] ~~All critical review-responses addressed~~ (N/A: none)
- [x] All significant review-responses addressed
- [x] Self-reviewed the diff for unrelated changes

**Review Responses:** RR-K1TI3IR (significant), RR-TTZQV69, RR-WOFKX15,
RR-TAS2TLD and RR-ZQHQBN1 addressed. RR-U6Q3J63 and RR-YEHPK6P won't fix,
RR-V2IEF82 deferred, each with a reason.

## Acceptance Verification

- [x] Each acceptance criterion tested (reference planning checklist)
- [x] Test evidence documented in implementation checklist

**Acceptance Status:**
1. PASS: the ticket lists every file that excludes postgres, with its group.
2. PASS: the converted tests pass with `-tags postgres` and
`RELA_TEST_DATABASE_REQUIRED=1`, with `-tags sqlite`, and on the default build.

## Documentation (enhancements only)

- [x] ~~Docs-checklist created and linked via `has-docs`~~ (N/A: test code only)
- [x] ~~User-facing documentation updated~~ (N/A: test code only)
- [x] ~~Docs-checklist marked as done~~ (N/A: test code only)

## Final Checks

- [x] Commit message explains the why, not just what
- [x] No TODOs or FIXMEs left unaddressed
- [x] Ready for another developer to use

## Pull Request

- [x] ~~Run `/pr` command to create PR and monitor CI~~ (N/A: the PR follows this
checklist)
