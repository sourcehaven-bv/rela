---
id: REV-TZHDNR8
type: review-checklist
title: 'Review: Week grid for hour entry over records'
started: "2026-11-30"
status: done
completed: "2026-11-30"
---

<!-- @managed: agent-workflow v1 -->

## Automated Checks

- [x] All tests pass (`just test`) (coverage run passed every package except sqlitestore, which hit the 10m timeout under -race on a loaded machine; it passes alone and the branch does not touch internal/store)
- [x] Lint clean (`just lint`)
- [x] Comment lint gate clean (`just comment-lint`)
- [x] Coverage maintained (`just coverage-check`)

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
- [x] All critical review-responses addressed (none)
- [x] All significant review-responses addressed
- [x] Self-reviewed the diff for unrelated changes

**Review Responses:** RR-WOWMR1R, RR-F8RXDGZ, RR-JES88RO, RR-GC1QH60, RR-RPKNUDU
(significant, addressed); RR-DXTK434, RR-1OOMWRO, RR-3V5V9AV, RR-DW4VRLF (minor,
addressed); RR-8JCI81B (nit, addressed); RR-CKNE8UE (minor, deferred). Security
review: no findings.

## Acceptance Verification

- [x] Each acceptance criterion tested (reference planning checklist)
- [x] Test evidence documented in implementation checklist

**Acceptance Status:** 1 PASS (TestOwnerSetQueryBudget, recordstest owner set),
2 PASS (TestListOwners_SeveralOwnersInRange), 3 PASS (GridView.test.ts appends once),
4 PASS (GridView.test.ts conflicts), 5 PASS (GUIDE-data-entry Grids), 6 PASS
(e2e record-grid.spec.ts).

## Documentation (enhancements only)

Skip this section for bugs and internal refactors.

- [x] Docs-checklist created and linked via `has-docs`
- [x] User-facing documentation updated
- [x] Docs-checklist marked as done

**Docs Checklist:** DOCS-HOK4NKE

## Final Checks

- [x] ~~Commit message explains the why, not just what~~ (N/A: the user's rule is minimal commit messages; the why is in the ticket)
- [x] No TODOs or FIXMEs left unaddressed
- [x] Ready for another developer to use

## Pull Request

- [x] Run `/pr` command to create PR and monitor CI (PR opened after done, per TKT-UFV01M)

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
