---
id: REV-E1N2C9T
type: review-checklist
title: 'Review: Make the rendered body diff item-level and link-safe'
started: "2026-12-01"
status: done
completed: "2026-12-01"
---

<!-- @managed: agent-workflow v1 -->

## Automated Checks

- [x] All tests pass (`just test`)
- [x] ~~Lint clean (`just lint`)~~ (N/A: Go lint; no Go change. Library typecheck and purity check pass; rela ESLint skips packages/)
- [x] Comment lint gate clean (`just comment-lint`)
- [x] ~~Coverage maintained (`just coverage-check`)~~ (N/A: Go coverage; no Go change)

## Code Review

- [x] Run `/code-review` command (invokes cranky-code-reviewer agent)
- [x] All critical review-responses addressed
- [x] All significant review-responses addressed
- [x] Self-reviewed the diff for unrelated changes

**Review Responses:** RR-NW0AFPP, RR-BVM4FD1, RR-X02M5O8, RR-ZGF5VO2,
RR-3OFAX37, RR-F7Z30YD, RR-0QMQ2W1, RR-1Z0KW2T, RR-43ESFDC, RR-UILCAGJ,
RR-WVPIZCB, RR-L2684IK

## Acceptance Verification

- [x] Each acceptance criterion tested (reference planning checklist)
- [x] Test evidence documented in implementation checklist

**Acceptance Status:**

1. PASS: `word-diffs list items that contain links and code`.
2. PASS: `shows an item inserted in a numbered list as one addition`.
3. PASS: `pairs an edited paragraph with its old version ...`.
4. PASS: `shows a ticked checkbox as a change of the box only`.
5. PASS: `marks a word that became bold`, `marks link text whose target changed`.
6. PASS: `escapes raw html`, `keeps markup typed as text escaped inside a change`.

## Documentation (enhancements only)

- [x] ~~Docs-checklist created and linked via `has-docs`~~ (N/A: no guide describes the diff rendering)
- [x] ~~User-facing documentation updated~~ (N/A: as above)
- [x] ~~Docs-checklist marked as done~~ (N/A: as above)

**Docs Checklist:** N/A

## Final Checks

- [x] Commit message explains the why, not just what
- [x] No TODOs or FIXMEs left unaddressed
- [x] Ready for another developer to use

## Pull Request

- [x] Run `/pr` command to create PR and monitor CI
