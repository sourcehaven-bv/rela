---
id: REV-6XOP2H8
type: review-checklist
title: 'Review: Incoming relation PATCH/DELETE judge meta on the path entity'
started: "2026-12-20"
completed: "2026-12-20"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Automated Checks

- [x] All tests pass (`just test`) (httpapi locally; CI runs the full suite)
- [x] Lint clean (`just lint`) (golangci-lint on httpapi)
- [x] Comment lint gate clean (`just comment-lint`)
- [x] Coverage maintained (`just coverage-check`) (tests added; no package lost tests)

## Code Review

- [x] Run `/code-review` command (invokes cranky-code-reviewer agent)
- [x] All critical review-responses addressed
- [x] All significant review-responses addressed
- [x] Self-reviewed the diff for unrelated changes

**Review Responses:** RR-WP9SLRP RR-U1VMKRA RR-VKQA23R RR-PS16XKJ RR-7UT7F3W

## Acceptance Verification

- [x] Each acceptance criterion tested (reference planning checklist)
- [x] Test evidence documented in implementation checklist

**Acceptance Status:** PASS: incoming PATCH, DELETE and create judge meta and
the ETag on the edge source, equal to a GET from the source, for faced and
unfaced sources.

## Documentation (enhancements only)

- [x] ~~Docs-checklist created and linked via `has-docs`~~ (N/A: bug fix; guides updated directly)
- [x] ~~User-facing documentation updated~~ (N/A: incoming writes now behave as documented for reads)
- [x] ~~Docs-checklist marked as done~~ (N/A: bug fix)

**Docs Checklist:** N/A

## Final Checks

- [x] Commit message explains the why, not just what
- [x] No TODOs or FIXMEs left unaddressed
- [x] Ready for another developer to use

## Pull Request

- [x] Run `/pr` command to create PR and monitor CI
