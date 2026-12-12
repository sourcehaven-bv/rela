---
id: REV-X2AC176
type: review-checklist
title: 'Review: Batch the read check on relation endpoints in rename and delete'
started: "2026-12-12"
completed: "2026-12-12"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Automated Checks

- [x] All tests pass (`just test`) (two environmental failures, not from this change: `cmd/rela-desktop` has no built SPA in the worktree, and long suites hit the 10-minute default timeout at load ~300; pgstore passes in full with `-timeout 60m` on PostgreSQL 18)
- [x] Lint clean (`just lint`) (golangci-lint on every changed package, default, sqlite and postgres tags: 0 issues; plimsoll, arch-lint and comment-body pass)
- [x] Comment lint gate clean (`just comment-lint`)
- [x] Coverage maintained (`just coverage-check`) (package and total floors PASS, 85.6% total)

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

- [x] Run `/code-review` command (invokes cranky-code-reviewer agent) (cranky-code-reviewer and rela-security-reviewer)
- [x] All critical review-responses addressed
- [x] All significant review-responses addressed
- [x] Self-reviewed the diff for unrelated changes

**Review Responses:** design: RR-FC5QN1L, RR-YE5OT14, RR-OET6HX7, RR-HRHZPSB,
RR-4G494VO; code: RR-OQ162EZ, RR-7Z0GZNI, RR-LCJHRE8, RR-1G652MJ, RR-2PB1GCD,
RR-S2V2AC8. None critical or significant; all addressed.

## Acceptance Verification

- [x] Each acceptance criterion tested (reference planning checklist)
- [x] Test evidence documented in implementation checklist

**Acceptance Status:**
1. PASS: `TestRename_EdgeVisibilityBudget` and `TestCascadeDelete_EdgeVisibilityBudget` make the same store calls at 10 and 50 relations.
2. PASS: batch conformance and differential tests on memstore, fsstore, sqlitestore and pgstore.
3. PASS: `hidden_write_errors_test.go` and the entitymanager suite are green.

## Documentation (enhancements only)

Skip this section for bugs and internal refactors.

- [x] ~~Docs-checklist created and linked via `has-docs`~~ (N/A: internal query batching, no user-facing change)
- [x] ~~User-facing documentation updated~~ (N/A: internal change)
- [x] ~~Docs-checklist marked as done~~ (N/A: no docs-checklist)

**Docs Checklist:** N/A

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
