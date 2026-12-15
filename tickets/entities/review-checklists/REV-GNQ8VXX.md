---
id: REV-GNQ8VXX
type: review-checklist
title: 'Review: named queries over several entity types'
started: "2026-12-14"
completed: "2026-12-14"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Automated Checks

- [x] All tests pass (`just test`) (one known failure and a longer time limit, see "Test run")
- [x] Lint clean (`just lint`)
- [x] Comment lint gate clean (`just comment-lint`)
- [x] Coverage maintained (`just coverage-check`) (measured before the recheck: the floors hold; total 83.9%, `httpapi` 89.5%)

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

- [x] ~~Run `/code-review` command~~ (N/A: an independent review of the branch was done instead; its fixes had a recheck; the fixes for the recheck have not had a review)
- [x] All critical review-responses addressed (RR-35A48AI)
- [x] All significant review-responses addressed
- [x] Self-reviewed the diff for unrelated changes

**Review Responses:** all addressed. Critical: RR-35A48AI.
Significant: RR-TIEW906, RR-TN9WBC9, RR-U59ERMI, RR-2YWJ73O, RR-5AOX24Z, RR-015EGZ8,
RR-PPWBM2U, RR-NH12OFX.
Minor: RR-HRYNT8J, RR-LIT2FDV, RR-54325WY, RR-8KC4FXQ, RR-JBC2BC1, RR-HEY25HP, RR-MBIYNXB, RR-73T83WL, RR-YAT1EK0, RR-LFZWHWS.
Nits: RR-2B72HOJ, RR-RM97WA7, RR-P2F1NE7, RR-5JV7MDT,
RR-CWYTKMG, RR-5SU1KZ6, RR-706AJUL, RR-SPP4UIY.

## Acceptance Verification

- [x] Each acceptance criterion tested (reference planning checklist)
- [x] Test evidence documented in implementation checklist

**Acceptance Status:**

1. PASS: the tests of the threat table pass on the memory store, and those that
take a store also on SQLite and PostgreSQL. `as_of` is tested on SQLite.
2. PASS: the existing list, query and golden tests pass. Of the recorded answers
only the `Link` header changed: it now repeats the request.
3. PASS: GUIDE-data-entry, section "Queries".
4. PASS: the two comments on `condition:` in `internal/dataentryconfig/config.go`.
5. PASS: `uiconf.Query` is the same type, so it has `EntityTypes` and `RowTypes`.

**Test run:** the whole suite passes with the race detector and coverage (total 86.0%),
except `TestChromeStyle_TargetsShippedClasses` in `cmd/rela-desktop`. That test needs a
built web client, and it also fails on the base commit in a checkout without one.
The suite ran with a limit of 120 minutes on a busy machine. In the PostgreSQL run,
one test failed once because the server had too many clients; the package passed
when run again.

**Web client:** the type check, lint, comment check and all tests pass on the
current changes, in a copy of the checkout with the locked packages.

## Documentation (enhancements only)

Skip this section for bugs and internal refactors.

- [x] Docs-checklist created and linked via `has-docs`
- [x] User-facing documentation updated
- [x] Docs-checklist marked as done

**Docs Checklist:** DOCS-NK9SLZR

## Final Checks

- [x] ~~Commit message explains the why, not just what~~ (N/A: the commits are short; the ticket gives the reasons)
- [x] No TODOs or FIXMEs left unaddressed
- [x] Ready for another developer to use

## Pull Request

- [x] ~~Run `/pr` command to create PR and monitor CI~~ (N/A: not opened yet; the ticket has to be done first)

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
