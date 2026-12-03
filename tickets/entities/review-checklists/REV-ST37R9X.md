---
id: REV-ST37R9X
type: review-checklist
title: 'Review: Kanban relation-column moves send a relations precondition'
started: "2026-12-03"
completed: "2026-12-03"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Automated Checks

- [x] ~~All tests pass (`just test`)~~ (Skipped locally: frontend-only change; the kanban (189) and i18n (40) tests pass locally, and CI runs the full suite on the PR)
- [x] ~~Lint clean (`just lint`)~~ (Skipped locally: no Go changes; eslint shows no errors on the changed files, and CI runs lint on the PR)
- [x] ~~Comment lint gate clean (`just comment-lint`)~~ (N/A: no Go changes; the TS doc comments stay under 10 lines with no comments in function bodies)
- [x] ~~Coverage maintained (`just coverage-check`)~~ (N/A: the Go coverage floors do not cover the frontend)

## Code Review

- [x] Run `/code-review` command (invokes cranky-code-reviewer agent)
- [x] All critical review-responses addressed (none found)
- [x] All significant review-responses addressed (none found)
- [x] Self-reviewed the diff for unrelated changes

**Review Responses:** RR-RU4G8OY, RR-4B1FVED, RR-ESP1A7F, RR-S704IO1, RR-N0S4GK9

## Acceptance Verification

- [x] Each acceptance criterion tested (reference planning checklist)
- [x] Test evidence documented in implementation checklist

**Acceptance Status:**
1. PASS: "re-points a dropped card with a full linkage" sends `preconditions.relations`.
2. PASS: "refuses a move when the stored edge changed since the board loaded" sends no PATCH and shows the conflict message.
3. PASS: `KanbanView.test.ts` property move without tokens sends no `preconditions` key.

## Documentation (enhancements only)

- [x] ~~Docs-checklist created and linked via `has-docs`~~ (N/A: no documented behavior changes)
- [x] ~~User-facing documentation updated~~ (N/A: same)
- [x] ~~Docs-checklist marked as done~~ (N/A: same)

**Docs Checklist:** N/A

## Final Checks

- [x] Commit message explains the why, not just what
- [x] No TODOs or FIXMEs left unaddressed
- [x] Ready for another developer to use

## Pull Request

- [x] Run `/pr` command to create PR and monitor CI
