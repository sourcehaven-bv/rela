---
id: REV-3CK4X3T
type: review-checklist
title: 'Review: Hour-tracking example project built on rows'
started: "2026-11-30"
completed: "2026-11-30"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Automated Checks

- [x] ~~All tests pass (`just test`)~~ (N/A: no Go or TS changes; CI runs them)
- [x] ~~Lint clean (`just lint`)~~ (N/A: no Go changes); markdownlint clean on the new files
- [x] ~~Comment lint gate clean~~ (N/A: no Go changes)
- [x] ~~Coverage maintained~~ (N/A: no code)

## Code Review

- [x] ~~Run `/code-review` command~~ (N/A: configuration-only example; self-reviewed and run in the app)
- [x] ~~All critical review-responses addressed~~ (N/A: none)
- [x] ~~All significant review-responses addressed~~ (N/A: none)
- [x] Self-reviewed the diff for unrelated changes

## Acceptance Verification

- [x] Each acceptance criterion tested (reference planning checklist)
- [x] Test evidence documented in implementation checklist

**Acceptance Status:** 1 PASS (validate and analyze clean). 2 PASS (list totals
and row editing verified in rela-server).

## Documentation (enhancements only)

- [x] ~~Docs-checklist created and linked via `has-docs`~~ (N/A: chore)
- [x] ~~User-facing documentation updated~~ (N/A: chore; examples/hours/README.md)
- [x] ~~Docs-checklist marked as done~~ (N/A: chore)

## Final Checks

- [x] Commit message explains the why, not just what
- [x] No TODOs or FIXMEs left unaddressed
- [x] Ready for another developer to use

## Pull Request

- [x] Run `/pr` command to create PR and monitor CI
