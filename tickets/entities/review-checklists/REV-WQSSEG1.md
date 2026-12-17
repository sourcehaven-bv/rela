---
id: REV-WQSSEG1
type: review-checklist
title: 'Review: Correct the test coverage claim of AM-filter-list-element-types'
started: "2026-12-15"
completed: "2026-12-15"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Automated Checks

- [x] ~~All tests pass (`just test`)~~ (N/A: one-line text correction in an automated-measure description, no code change)
- [x] ~~Lint clean (`just lint`)~~ (N/A: one-line text correction in an automated-measure description, no code change)
- [x] ~~Comment lint gate clean (`just comment-lint`)~~ (N/A: one-line text correction in an automated-measure description, no code change)
- [x] ~~Coverage maintained (`just coverage-check`)~~ (N/A: one-line text correction in an automated-measure description, no code change)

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

- [x] ~~Run `/code-review` command (invokes cranky-code-reviewer agent)~~ (N/A: one-line text correction in an automated-measure description, no code change)
- [x] ~~All critical review-responses addressed~~ (N/A: one-line text correction in an automated-measure description, no code change)
- [x] ~~All significant review-responses addressed~~ (N/A: one-line text correction in an automated-measure description, no code change)
- [x] Self-reviewed the diff for unrelated changes

**Review Responses:** <!-- List IDs of review-response entities created, e.g.,
RR-xxxx -->

## Acceptance Verification

- [x] ~~Each acceptance criterion tested (reference planning checklist)~~ (N/A: one-line text correction in an automated-measure description, no code change)
- [x] ~~Test evidence documented in implementation checklist~~ (N/A: one-line text correction in an automated-measure description, no code change)

**Acceptance Status:**
<!-- For each acceptance criterion, state PASS/FAIL with evidence -->

## Documentation (enhancements only)

Skip this section for bugs and internal refactors.

- [x] ~~Docs-checklist created and linked via `has-docs`~~ (N/A: one-line text correction in an automated-measure description, no code change)
- [x] ~~User-facing documentation updated~~ (N/A: one-line text correction in an automated-measure description, no code change)
- [x] ~~Docs-checklist marked as done~~ (N/A: one-line text correction in an automated-measure description, no code change)

**Docs Checklist:** <!-- e.g., DOCS-xxxx -->

## Final Checks

- [x] ~~Commit message explains the why, not just what~~ (N/A: one-line text correction in an automated-measure description, no code change)
- [x] ~~No TODOs or FIXMEs left unaddressed~~ (N/A: one-line text correction in an automated-measure description, no code change)
- [x] ~~Ready for another developer to use~~ (N/A: one-line text correction in an automated-measure description, no code change)

## Pull Request

- [x] ~~Run `/pr` command to create PR and monitor CI~~ (N/A: one-line text correction in an automated-measure description, no code change)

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
