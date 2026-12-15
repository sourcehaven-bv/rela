---
id: REV-62B6J5T
type: review-checklist
title: 'Review: Test the recorded channel shape check on postgres'
started: "2026-12-15"
completed: "2026-12-15"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Automated Checks

- [x] All tests pass: the new test on the default, sqlite and postgres builds.
CI runs the rest.
- [x] Lint clean: `internal/appbuild` on the default, postgres and memorybackend
builds.
- [x] ~~Comment lint gate clean~~ (N/A: CI runs it; no doc links added)
- [x] ~~Coverage maintained~~ (N/A: test code only)

## Code Review

- [x] ~~Run `/code-review` command~~ (N/A: one test of 30 lines, self-reviewed)
- [x] ~~All critical review-responses addressed~~ (N/A: none)
- [x] ~~All significant review-responses addressed~~ (N/A: none)
- [x] Self-reviewed the diff for unrelated changes

## Acceptance Verification

- [x] Each acceptance criterion tested (reference planning checklist)
- [x] Test evidence documented in implementation checklist

**Acceptance Status:** 1. PASS.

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
