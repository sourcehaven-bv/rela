---
id: REV-BQ6L7KI
type: review-checklist
title: 'Review: Named queries in app.yaml for downstream UIs'
started: "2026-12-13"
completed: "2026-12-13"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Automated Checks

- [x] All tests pass (`just test`)
- [x] Lint clean (`just lint`)
- [x] Comment lint gate clean (`just comment-lint`)
- [x] ~~Coverage maintained~~ (deferred to CI: the new code has tests)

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

- [x] Independent review of the diff, covering security and correctness, by a fresh agent
- [x] All critical review-responses addressed
- [x] All significant review-responses addressed
- [x] Self-reviewed the diff for unrelated changes

**Review Responses:** RR-JIK73EG, RR-M2PEP8C, RR-9ARPXQ6, RR-AQJ7X6O, RR-3SZOZWW

## Acceptance Verification

- [x] Each acceptance criterion tested (reference planning checklist)
- [x] Test evidence documented in implementation checklist

**Acceptance Status:**
- PASS: a query read returns the rows of the list read under an ACL (TestNamedQuery_SelectsUnderACL, TestNamedQuery_NeverWidens).
- PASS: undeclared parameters give 400, unknown and wrong-type queries 404 (TestNamedQuery_ThroughRouterUnderACL).
- PASS: hidden and missing contexts give the same 404 (TestNamedQuery_HiddenContextIsIndistinguishable).
- PASS: unworkable queries fail at load (TestValidateQueriesRefuses, TestValidateQueriesRefusesUnworkable).
- PASS: a project with only the old file name is refused (TestDirRefusesRenamedFile, TestRenamedConfigIsRefused, and by hand).
- PASS: the guide has a section "Queries".

## Documentation (enhancements only)

Skip this section for bugs and internal refactors.

- [x] Docs-checklist created and linked via `has-docs`
- [x] User-facing documentation updated
- [x] Docs-checklist marked as done

**Docs Checklist:** DOCS-Y2H9ZTZ

## Final Checks

- [x] Commit message explains the why, not just what
- [x] No TODOs or FIXMEs left unaddressed
- [x] Ready for another developer to use

## Pull Request

- [x] PR opened next; CI status is recorded on GitHub (TKT-UFV01M)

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
