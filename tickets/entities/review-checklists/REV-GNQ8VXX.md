---
id: REV-GNQ8VXX
type: review-checklist
title: 'Review: named queries over several entity types'
started: "2026-12-14"
status: in-progress
---

<!-- @managed: agent-workflow v1 -->

## Automated Checks

- [ ] All tests pass (`just test`)
- [ ] Lint clean (`just lint`)
- [x] Comment lint gate clean (`just comment-lint`)
- [ ] Coverage maintained (`just coverage-check`)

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

- [ ] Run `/code-review` command (invokes cranky-code-reviewer agent)
- [ ] All critical review-responses addressed
- [ ] All significant review-responses addressed
- [ ] Self-reviewed the diff for unrelated changes

**Review Responses:** none yet; the code review has not been done.

## Acceptance Verification

- [x] Each acceptance criterion tested (reference planning checklist)
- [x] Test evidence documented in implementation checklist

**Acceptance Status:**

1. PASS: the tests of the threat table pass on the memory store, and those that
take a store also on SQLite and PostgreSQL. `as_of` is tested on SQLite.
2. PASS: the existing list, query and golden tests pass; no recorded answer
changed.
3. PASS: GUIDE-data-entry, section "Queries".
4. PASS: the two comments on `condition:` in `internal/dataentryconfig/config.go`.
5. PASS: `uiconf.Query` is the same type, so it has `EntityTypes` and `RowTypes`.

**Test run:** `go test ./...` passes except `TestChromeStyle_TargetsShippedClasses`
in `cmd/rela-desktop`. That test needs a built web client, and it also fails on the
base commit in a checkout without one.

## Documentation (enhancements only)

Skip this section for bugs and internal refactors.

- [x] Docs-checklist created and linked via `has-docs`
- [x] User-facing documentation updated
- [x] Docs-checklist marked as done

**Docs Checklist:** DOCS-NK9SLZR

## Final Checks

- [ ] Commit message explains the why, not just what
- [ ] No TODOs or FIXMEs left unaddressed
- [ ] Ready for another developer to use

## Pull Request

- [ ] Run `/pr` command to create PR and monitor CI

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
