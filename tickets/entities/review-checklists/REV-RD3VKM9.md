---
id: REV-RD3VKM9
type: review-checklist
title: 'Review: Change list says when the text of an entity changed'
started: "2026-12-22"
status: done
completed: "2026-12-22"
---

<!-- @managed: agent-workflow v1 -->

## Automated Checks

- [x] All tests pass (full run with `-race`: all packages pass; run by hand with `-timeout 60m`, because `sqlitestore` needs more than 10 minutes on a loaded machine)
- [x] Lint clean (`golangci-lint` on the changed packages: 0 issues for all four tag sets; the repository-wide `just lint` timed out on a loaded machine, so CI has to confirm it)
- [x] Comment lint gate clean (`just comment-lint`)
- [x] Coverage maintained (`go-test-coverage` on that run: all thresholds pass, total 86.1%)

**Comment findings.** `just comment-report` lists the advisory rules
(duplication, nil-contract, param-contract, restatement). They are not a merge
gate, but a finding your diff *introduces* should be fixed or suppressed — don't
grow the backlog.

Every rule is a heuristic over prose, so false positives are expected. To
suppress one, prefer the inline form on the declaration line, which travels with
the code and is reviewed in this diff:

```go
func f(p string) {} //commentlint:ignore param-contract  p is contained by Clone
```

Use `.commentlint.yml` (`ignore:` path globs, `allow-phrases:`) only when the
same prose recurs across many sites. A reason is required either way — an
unexplained suppression is a finding nobody can re-evaluate later.

## Code Review

- [x] ~~Run `/code-review` command (invokes cranky-code-reviewer agent)~~ (N/A: a separate agent that did not write the code reviewed the branch instead; findings below)
- [x] All critical review-responses addressed
- [x] All significant review-responses addressed
- [x] Self-reviewed the diff for unrelated changes

**Review Responses:** None filed as entities.

Two independent reviews were done by agents that did not write the code. The numbers are those of the reviews.

First review:

- 2, must fix: the reader now accepts every property name the schema allows, keeps `content_changed` for all of them, and applies the visibility rule to each. TestEntityChanges_UnusualPropertyNames.

The author extended this to names with a comma or a semicolon.

Second review:

- 1, medium: a summary stays below the length of a stored field, so the body mark and the hook always fit. The reader leaves out a name that is not stored whole. TestSummaries_FitAStoredField, TestEntityChanges_SummaryAtTheLimit.
- 2, low: the number of visibility checks grows with the number of names. TestEntityChanges_ManyNamesAskOncePerName.
- 3, low: a backslash in a name is escaped too. TestUpdatedNames_EscapesSeparators.
- 4, accepted: names in older records are not escaped. The audit log guide documents how they are read.
- 5, docs: the audit log guide states exactly when an update is shown, `hide_system` included.

The changes for the second review had no third independent review.

## Acceptance Verification

- [x] Each acceptance criterion tested (reference planning checklist)
- [x] Test evidence documented in implementation checklist

**Acceptance Status:**

- AC1 PASS: TestSummaries_FitAStoredField, TestAudit_UpdateSummaryNamesBodyChange, TestSaveHook_BodyChangeSummary.
- AC2 PASS: TestEntityChanges_ContentChanged, TestEntityChanges_CombinedContentChanged.
- AC3 PASS: TestEntityChanges_SummaryNamesNoHiddenProperty, TestEntityChanges_UnusualPropertyNames, TestEntityChanges_SummaryAtTheLimit, TestChangeLog_DeclaredNameWithComma.
- AC4 PASS: TestAudit_UpdateSummaryNamesBodyChange, TestChangeSummary.

## Documentation (enhancements only)

Skip this section for bugs and internal refactors.

- [x] Docs-checklist created and linked via `has-docs`
- [x] User-facing documentation updated
- [x] Docs-checklist marked as done

**Docs Checklist:** DOCS-4PTPIBB

## Final Checks

- [x] Commit message explains the why, not just what
- [x] No TODOs or FIXMEs left unaddressed
- [x] Ready for another developer to use

## Pull Request

- [x] ~~Run `/pr` command to create PR and monitor CI~~ (N/A: the coordinator opens the PR for the branch)

<!--
Deliberately NOT tracked here: the PR URL and whether CI passed.

Both post-date this checklist. `/pr` requires the ticket to be `done` and
validating clean before it opens the PR, and a `done` review-checklist may have
no unchecked items — so an item asking for the PR URL can only be satisfied by a
PR that does not exist yet. Checking it early would mean asserting "CI passed"
before CI ran, which turns the checklist from evidence into a formality.

GitHub records both authoritatively, and the branch and commit messages carry
the ticket ID, so the ticket-to-PR link is recoverable without duplicating it
here. See TKT-UFV01M. -->
