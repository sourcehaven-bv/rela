---
id: REV-CABZQ7I
type: review-checklist
title: 'Review: Lists that show several entity types'
started: "2026-12-11"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Automated Checks

- [x] All tests pass (`just test`) (go test ./... through `just coverage-check`: all packages ok; SPA: 7241 tests pass)
- [x] Lint clean (`just lint`) (golangci-lint on changed packages: 0 issues; arch-lint, plimsoll OK; eslint clean)
- [x] Comment lint gate clean (`just comment-lint`) (commentlint gate and comment-body gate pass)
- [x] Coverage maintained (`just coverage-check`) (package and total thresholds PASS)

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

- [x] Run `/code-review` command (invokes cranky-code-reviewer agent) (cranky-code-reviewer and rela-security-reviewer on the server diff)
- [x] All critical review-responses addressed (RR-FZROYH1: roll-up sort)
- [x] All significant review-responses addressed
- [x] Self-reviewed the diff for unrelated changes

**Review Responses:** RR-16GKUZQ, RR-4NFVQTN, RR-4NW6UM6, RR-52HBBLE, RR-7TF6C9O, RR-8LHXDW7, RR-9ON458S, RR-AZZHOL4, RR-D7ZLET6, RR-DFQZ7GI, RR-FX17CE8, RR-FZROYH1, RR-H74DK2I, RR-IZEB6DQ, RR-JGCX2ME, RR-K3AVLVY, RR-N3XBS2F, RR-NP2AVCG, RR-O2COOZT, RR-PMWP7ZG, RR-PYG6987, RR-QSACG30, RR-QYLQ9B5, RR-S3F3UZ5, RR-TJ10LYJ, RR-VYGF920, RR-X51L5U0, RR-ZODO4O2. Design review: 16, all addressed. Code and security review: 12; 10 addressed, 1 deferred with reason (merge sort tests), 1 addressed in the SPA (pager).

## Acceptance Verification

- [x] Each acceptance criterion tested (reference planning checklist)
- [x] Test evidence documented in implementation checklist (IMPL-DFZZYII)

**Acceptance Status:**
- Config accepts entity_types, expands abstract types, collapses one type: PASS (TestValidateConfig_MultiTypeList*).
- Load errors for every refused shape: PASS (TestValidateConfig_MultiTypeListErrors, 19 cases).
- Merged rows equal one reference order on every page: PASS (TestMultiTypeList_MatchesReference).
- Row gate, field gate and world per type: PASS (TestMultiTypeList_TypeWithoutReadGrant, _SortOnFieldHiddenOnOneType, _UnderAWorld, _WithoutIdentityFailsClosed).
- Condition per type, fails closed: PASS (TestMultiTypeList_ConditionPerType, conditionlint tests).
- Bounded cost: PASS (TestQueryBudget_MultiTypeListPageIsSizeIndependent, sorted and unsorted).
- Live route: PASS (TestParseLivePath_ListRows).
- SPA reads by list id, labels rows, offers create per type: PASS (EntityList.multitype.test.ts).

## Documentation (enhancements only)

Skip this section for bugs and internal refactors.

- [x] Docs-checklist created and linked via `has-docs`
- [x] User-facing documentation updated (GUIDE-data-entry, docs/data-entry.md)
- [x] Docs-checklist marked as done

**Docs Checklist:** DOCS-OSFCVM1

## Final Checks

- [x] Commit message explains the why, not just what
- [x] No TODOs or FIXMEs left unaddressed
- [x] Ready for another developer to use

## Pull Request

- [x] ~~Run `/pr` command~~ (N/A here: the PRs are opened after the ticket is done; see the note below)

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
