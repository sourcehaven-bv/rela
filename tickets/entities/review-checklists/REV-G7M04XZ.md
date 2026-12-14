---
id: REV-G7M04XZ
type: review-checklist
title: 'Review: Property triggers fire on a decimal list whose values did not change'
started: "2026-12-14"
completed: "2026-12-14"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Automated Checks

- [x] ~~All tests pass (`just test`)~~ (N/A: full suite left to CI; flowcfg, appbuild, entitymanager and the trigger and patch tests of httpapi pass locally)
- [x] Lint clean (`just lint`) (golangci-lint: 0 issues on the changed packages)
- [x] Comment lint gate clean (`just comment-lint`) (comment-lint and comment-body pass)
- [x] ~~Coverage maintained (`just coverage-check`)~~ (N/A: not run locally, CI checks the floors; the new code is covered by tests)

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

- [x] Run `/code-review` command (invokes cranky-code-reviewer agent) (cranky-code-reviewer; no security review, the change is one comparison without new input or access)
- [x] All critical review-responses addressed (none)
- [x] All significant review-responses addressed (none)
- [x] Self-reviewed the diff for unrelated changes (done)

**Review Responses:** RR-4EFWNKK

## Acceptance Verification

- [x] Each acceptance criterion tested (reference planning checklist) (TestPatch_DecimalListTrigger and TestPropertyTrigger_NonStringValues)
- [x] Test evidence documented in implementation checklist (IMPL-VIUE67B)

**Acceptance Status:** PASS: a decimal list written back with the same numbers
fires nothing; a changed, reordered, added or removed element fires.

## Documentation (enhancements only)

Skip this section for bugs and internal refactors.

- [x] ~~Docs-checklist created and linked via `has-docs`~~ (N/A: bug)
- [x] User-facing documentation updated (flows guide, trigger events)
- [x] ~~Docs-checklist marked as done~~ (N/A: bug)

**Docs Checklist:** <!-- e.g., DOCS-xxxx -->

## Final Checks

- [x] Commit message explains the why, not just what (done)
- [x] No TODOs or FIXMEs left unaddressed (checked in the diff)
- [x] Ready for another developer to use (yes)

## Pull Request

- [x] Run `/pr` command to create PR and monitor CI (follows after this ticket is done)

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
