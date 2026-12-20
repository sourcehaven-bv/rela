---
id: REV-1DBSUP2
type: review-checklist
title: 'Review: Renumber after an explicit order write rewrites other sources'' edges unchecked on the data-entry path'
started: "2026-12-20"
completed: "2026-12-20"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Automated Checks

- [x] All tests pass (`just test`) (entitymanager and httpapi locally; CI runs the full suite)
- [x] Lint clean (`just lint`) (golangci-lint on entitymanager and httpapi)
- [x] Comment lint gate clean (`just comment-lint`)
- [x] Coverage maintained (`just coverage-check`) (tests added; no package lost tests)

## Code Review

- [x] Run `/code-review` command (invokes cranky-code-reviewer agent)
- [x] All critical review-responses addressed
- [x] All significant review-responses addressed
- [x] Self-reviewed the diff for unrelated changes

**Review Responses:** RR-VECKGS0 RR-9ZGA0QY RR-H4M6HM1

## Acceptance Verification

- [x] Each acceptance criterion tested (reference planning checklist)
- [x] Test evidence documented in implementation checklist

**Acceptance Status:** PASS: an explicit order write or move that rewrites
another source's edge needs that source's update grant and order-key grant, on
both handles, and is refused with 403 otherwise.

## Documentation (enhancements only)

- [x] ~~Docs-checklist created and linked via `has-docs`~~ (N/A: bug fix; guides updated directly)
- [x] ~~User-facing documentation updated~~ (N/A: the renumber now follows the rule moves already documented)
- [x] ~~Docs-checklist marked as done~~ (N/A: bug fix)

**Docs Checklist:** N/A

## Final Checks

- [x] Commit message explains the why, not just what
- [x] No TODOs or FIXMEs left unaddressed
- [x] Ready for another developer to use

## Pull Request

- [x] Run `/pr` command to create PR and monitor CI
