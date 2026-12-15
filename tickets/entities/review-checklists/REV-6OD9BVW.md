---
id: REV-6OD9BVW
type: review-checklist
title: 'Review: The sort of a list read has no limit on its properties'
started: "2026-12-14"
completed: "2026-12-14"
status: done
---

<!-- @managed: agent-workflow v1 -->

The fix is part of the branch of TKT-6N63RJ1. The checks of the whole branch, with
their results, are in REV-GNQ8VXX.

## Automated Checks

- [x] Tests of the fix pass (TestParseSortParam_RepeatedProperty and TestListSort_IsBounded)
- [x] The other checks are recorded in REV-GNQ8VXX

## Code Review

- [x] ~~Run `/code-review` command~~ (N/A: the review of TKT-6N63RJ1 found this bug; the fix itself has not had a second review)
- [x] Self-reviewed the diff for unrelated changes

**Review Responses:** on TKT-6N63RJ1.

## Acceptance Verification

- [x] Each acceptance criterion tested

**Acceptance Status:** PASS: the test that repeats properties and passes the limit fails without the fix and passes
with it.

## Documentation (enhancements only)

N/A: bug fix. GUIDE-data-entry describes the limits of the query routes.
