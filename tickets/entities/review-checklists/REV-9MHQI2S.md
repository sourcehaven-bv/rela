---
id: REV-9MHQI2S
type: review-checklist
title: 'Review: List rows carry per-field _versions'
started: "2026-12-03"
completed: "2026-12-03"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Automated Checks

- [x] All tests pass (`just test`) (CI on #208 and #213, all checks green; the follow-up face test passes locally)
- [x] Lint clean (`just lint`) (CI Lint job on #208 and #213)
- [x] Comment lint gate clean (`just comment-lint`) (CI Comment lint job on #208 and #213)
- [x] Coverage maintained (`just coverage-check`) (CI coverage gate on #208 and #213)

## Code Review

- [x] Run `/code-review` command (invokes cranky-code-reviewer agent) (run after merge, on c2b516569 and ff0207699)
- [x] All critical review-responses addressed
- [x] All significant review-responses addressed (RR-X6WLMX2 addressed; RR-VK7VOL5 deferred to BUG-70P4Y27 because it predates this ticket)
- [x] Self-reviewed the diff for unrelated changes

**Review Responses:** RR-BXXG0YR, RR-VK7VOL5, RR-X6WLMX2, RR-L1FT90B,
RR-HCZQUG1, RR-BEQOJMG, RR-BPDUVC8, RR-JGB8F50, RR-B866BBH

## Acceptance Verification

- [x] Each acceptance criterion tested (reference planning checklist)
- [x] Test evidence documented in implementation checklist

**Acceptance Status:**
1. PASS: `TestV1ListEntities_RowVersions`; faced rows: `TestV1ListEntities_FacedRowVersionsMatchGet`.
2. PASS: same test, table cases for content.
3. PASS: same test, stale token gets 412.
4. PASS: `KanbanView.test.ts`, row token sent on a column move.

## Documentation (enhancements only)

- [x] Docs-checklist created and linked via `has-docs`
- [x] User-facing documentation updated
- [x] Docs-checklist marked as done

**Docs Checklist:** DOCS-HTIVRK9

## Final Checks

- [x] Commit message explains the why, not just what
- [x] No TODOs or FIXMEs left unaddressed
- [x] Ready for another developer to use

## Pull Request

- [x] Run `/pr` command to create PR and monitor CI (#208 and #213 opened and merged; this closing PR carries the ticket records and the face test)
