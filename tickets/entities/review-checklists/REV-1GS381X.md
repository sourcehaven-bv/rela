---
id: REV-1GS381X
type: review-checklist
title: 'Review: The cost of a search grows with its text without a limit'
started: "2026-12-14"
completed: "2026-12-14"
status: done
---

<!-- @managed: agent-workflow v1 -->

The fix is part of the branch of TKT-6N63RJ1. The checks of the whole branch, with
their results, are in REV-GNQ8VXX.

## Automated Checks

- [x] Tests of the fix pass (TestTerms and TestIndex_SearchLimits)
- [x] The other checks are recorded in REV-GNQ8VXX

## Code Review

- [x] ~~Run `/code-review` command~~ (N/A: the review of TKT-6N63RJ1 found this bug; the fix itself has not had a second review)
- [x] Self-reviewed the diff for unrelated changes

**Review Responses:** on TKT-6N63RJ1.

## Acceptance Verification

- [x] Each acceptance criterion tested

**Acceptance Status:** PASS: the test that runs a search over the limits fails without the fix and passes
with it.

## Documentation (enhancements only)

N/A: bug fix. GUIDE-data-entry describes the limits.
