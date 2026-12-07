---
id: REV-LS52M0N
type: review-checklist
title: 'Review: Add the rela-deck server binary next to rela-server'
started: "2026-12-07"
completed: "2026-12-07"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Automated Checks

- [x] All tests pass (`just test`; changed packages and archguard run locally, the full suite runs in CI)
- [x] Lint clean (`just lint`)
- [x] Comment lint gate clean (`just comment-lint`)
- [x] Coverage maintained (`just coverage-check`; serverui at 80% without the SPA build)

**Comment findings.** None introduced.

## Code Review

- [x] Run `/code-review` command (invokes cranky-code-reviewer agent)
- [x] All critical review-responses addressed
- [x] All significant review-responses addressed
- [x] Self-reviewed the diff for unrelated changes

**Review Responses:** RR-0PA0855 RR-1TZN939 RR-25BR7ER RR-27VFU9J RR-2J2ND2T
RR-3FCDIAK RR-3U7BNIJ RR-45Y23M9 RR-76CST3I RR-89L31K3 RR-8HHAOPO RR-9KW3ZF2
RR-B3PLOP1 RR-B4JGLMR RR-C8JY3FM RR-D6Y3CYX RR-M87EXYZ RR-U59E1PC

## Acceptance Verification

- [x] Each acceptance criterion tested (reference planning checklist)
- [x] Test evidence documented in implementation checklist

**Acceptance Status:** 1-4 PASS; evidence in the implementation checklist.

## Documentation (enhancements only)

- [x] ~~Docs-checklist created and linked via `has-docs`~~ (N/A: chore; the guide and release header are updated in this change)
- [x] ~~User-facing documentation updated~~ (N/A: done in this change, see GUIDE-data-entry)
- [x] ~~Docs-checklist marked as done~~ (N/A: chore)

**Docs Checklist:** N/A

## Final Checks

- [x] Commit message explains the why, not just what
- [x] No TODOs or FIXMEs left unaddressed
- [x] Ready for another developer to use

## Pull Request

- [x] Run `/pr` command to create PR and monitor CI
