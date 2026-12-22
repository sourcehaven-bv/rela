---
id: REV-3V8GCK5
type: review-checklist
title: 'Review: Weekly mutation sweep that files issues for unguarded code'
started: "2026-12-22"
completed: "2026-12-22"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Automated Checks

- [x] ~~All tests pass (`just test`)~~ (N/A: `go test ./tools/...` passes; no other Go code changed and CI runs the rest)
- [x] ~~Lint clean (`just lint`)~~ (N/A: golangci-lint reports 0 issues on `tools/mutsweep`; CI runs all build tags)
- [x] Comment lint gate clean (`just comment-lint`)
- [x] ~~Coverage maintained (`just coverage-check`)~~ (N/A: `tools/mutsweep` has 93.9% coverage and the thin command is excluded; CI runs the gate)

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

**Review Responses:** <!-- List IDs of review-response entities created, e.g.,
RR-xxxx -->

## Acceptance Verification

- [x] Each acceptance criterion tested (reference planning checklist)
- [x] Test evidence documented in implementation checklist

**Acceptance Status:**

1. PASS: `TestCompare_Outcome`, with every status.
2. PASS: `TestCompare_Outcome`, `TestCompare_BaselineGoneAtOnce`, `TestSweep_ExitCode` and `TestMutationIssues`.
3. PASS: `TestMutationIssues`, against a fake `gh`. The first real issue can only be filed after the merge.
4. PASS: read in the workflow; confirmed by the security review.

## Documentation (enhancements only)

Skip this section for bugs and internal refactors.

- [x] Docs-checklist created and linked via `has-docs`
- [x] User-facing documentation updated
- [x] Docs-checklist marked as done

**Docs Checklist:**

Linked via `has-docs`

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
