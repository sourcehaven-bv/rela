---
id: REV-WSXI6K7
type: review-checklist
title: 'Review: hide_empty_fields on an entry properties section'
started: "2026-12-16"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Automated Checks

- [x] All tests pass (`just test`): the touched packages (`dataentryconfig`, `httpapi`, `apiwire/v1`) pass locally; CI runs the full suite
- [x] Lint clean (`just lint`): golangci-lint on the touched packages
- [x] Comment lint gate clean (`just comment-lint`): clean; `commentbody` gate clean
- [x] Coverage maintained (`just coverage-check`): every new branch has a test; CI checks coverage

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

**Review Responses:** RR-OTJUVZA, RR-4KVB0CC, RR-ORY7QN0 (all addressed). The
code review found no issue in the server code; the SPA findings are on
rela-deck TKT-80JY31.

## Acceptance Verification

- [x] Each acceptance criterion tested (reference planning checklist)
- [x] Test evidence documented in implementation checklist

**Acceptance Status:**
1. PASS: `TestSectionHideEmptyFields_DecodesFromYAML`.
2. PASS: `TestSectionHideEmptyFields_AcceptsEntryProperties`, `_RefusedElsewhere`, `_RefusedInSidePanel`.
3. PASS: `TestSectionHideEmpty_RefusesContradictions/on_the_entry`.
4. PASS: `TestView_HideEmptyFieldsPassthrough`; rela-deck e2e against this branch.

## Documentation (enhancements only)

Skip this section for bugs and internal refactors.

- [x] Docs-checklist created and linked via `has-docs`
- [x] User-facing documentation updated
- [x] Docs-checklist marked as done

**Docs Checklist:** DOCS-P2KKJOJ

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
