---
id: REV-2OZ3ZV8
type: review-checklist
title: 'Review: Copy guard runs named validation rules and explains a refusal'
started: "2026-12-12"
completed: "2026-12-12"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Automated Checks

- [x] All tests pass: the touched packages (metamodel, validation, validator, entitymanager, httpapi, appbuild, pkg/apiwire) pass locally; the full suite runs in CI
- [x] Lint clean: golangci-lint on the changed packages, arch-lint, plimsoll, comment-body and lint-md all pass
- [x] Comment lint gate clean (`just comment-lint`)
- [x] ~~Coverage maintained~~ (deferred to CI: every new file has tests and no package lost tests; the floor check needs the full suite)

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

- [x] Code review run: cranky-code-reviewer and rela-security-reviewer
- [x] All critical review-responses addressed (none raised)
- [x] All significant review-responses addressed (RR-VU0R6C8, RR-FOHCQTE)
- [x] Self-reviewed the diff for unrelated changes

**Review Responses:** RR-VU0R6C8, RR-FOHCQTE, RR-1QDHKJN, RR-JHXRYHB,
RR-S0LTGB1, RR-1LJKCDN, RR-RI4Z5U5, RR-WI61K4S

## Acceptance Verification

- [x] Each acceptance criterion tested (reference planning checklist)
- [x] Test evidence documented in implementation checklist

**Acceptance Status:**

- PASS: a violation refuses the copy with 422 and the rule messages
(TestCopyChecks_RefusalNamesTheReadableFailures, browser demo).
- PASS: messages never name an unreadable entity (SEC-1 assertion; a
mutation granting read makes it appear).
- PASS: the copy runs when the rules hold (TestCopyChecks_CopyRunsWhenTheRuleHolds,
browser demo landed on the published face).
- PASS: offers do not run the rules and carry checks: true.
- PASS: undeclared, wrong-type, wrong-face and uncompilable rules fail at load.
- PASS: the web app shows the messages at the copy button (rela-deck tests and
browser demo).

## Documentation (enhancements only)

Skip this section for bugs and internal refactors.

- [x] Docs-checklist created and linked via `has-docs`
- [x] User-facing documentation updated
- [x] Docs-checklist marked as done

**Docs Checklist:** DOCS-PLMHZHD

## Final Checks

- [x] Commit message explains the why, not just what
- [x] No TODOs or FIXMEs left unaddressed
- [x] Ready for another developer to use

## Pull Request

- [x] PR opened next with /pr; CI status is recorded on GitHub (TKT-UFV01M)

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
