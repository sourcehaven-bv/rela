---
id: REV-HZ44UQV
type: review-checklist
title: 'Review: Search structured filters and sort: match hidden field values'
started: "2026-12-20"
completed: "2026-12-20"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Automated Checks

- [x] All tests pass (`just test`): the affected suites pass locally on the backends listed in the implementation checklist; CI runs the full suite
- [x] Lint clean (`just lint`)
- [x] Comment lint gate clean (`just comment-lint`)
- [x] Coverage maintained (`just coverage-check`): CI checks the floors; the change adds tests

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

- [x] Run `/code-review` command (invokes cranky-code-reviewer agent)
- [x] All critical review-responses addressed
- [x] All significant review-responses addressed
- [x] Self-reviewed the diff for unrelated changes

**Review Responses:** Design review: RR-CRKSI3K, RR-E1QSU4C, RR-GXR4R4K,
RR-JTCOJ32, RR-D8W20GO, RR-WE32LGI, RR-YMDPDE6, RR-TTTDNQ3. Security review:
RR-992ONO1. Code review: RR-3AUBGTE (deferred to BUG-9QQQ83Q), RR-HG8PRJY,
RR-LQI3FX7, RR-TP759GL, RR-3RG0G48, RR-SVZB6WJ, RR-YWBZ31U, RR-MW1S0OU,
RR-N60T563.

## Acceptance Verification

- [x] Each acceptance criterion tested (reference planning checklist)
- [x] Test evidence documented in implementation checklist

**Acceptance Status:**
- PASS: every /_search structured term and sort: key on a property the reader does not see on every row is refused with 400 property_not_visible before the searcher runs (TestSearchFieldGate_HiddenPropertyRejected, TestSearchFieldGate_TypeParamAndGroupBy).
- PASS: the gate covers page, total, groups and position: searchPage, searchGroups, searchPosition and resolveScope take a gatedSearchQuery (TestGatedSearchQuery_BuiltOnlyByTheGate, TestExecuteQueryCallers).
- PASS: _position?scope=search is refused on the store path and the Go path, with and without type (TestSearchFieldGate_PositionRejected).
- PASS: the refusal does not depend on rows (TestSearchFieldGate_NoRows); visible properties and privileged roles still work (TestSearchFieldGate_VisiblePropertyServed).

## Documentation (enhancements only)

Skip this section for bugs and internal refactors.

- [x] ~~Docs-checklist created and linked via `has-docs`~~ (N/A: bug fix; the guide change is listed under user-facing documentation)
- [x] User-facing documentation updated: GUIDE-data-entry.md Hidden properties in a search; docs/data-entry.md regenerated
- [x] ~~Docs-checklist marked as done~~ (N/A: bug fix; the guide change is listed under user-facing documentation)

**Docs Checklist:** <!-- e.g., DOCS-xxxx -->

## Final Checks

- [x] Commit message explains the why, not just what
- [x] No TODOs or FIXMEs left unaddressed
- [x] Ready for another developer to use

## Pull Request

- [x] Run `/pr` command to create PR and monitor CI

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
