---
id: REV-YSQYOG3
type: review-checklist
title: 'Review: Roll-up avg function'
started: "2026-12-20"
completed: "2026-12-20"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Automated Checks

- [x] All tests pass (`just test`): the affected suites pass locally on the backends listed in the implementation checklist; CI runs the full suite
- [x] Lint clean (`just lint`)
- [x] Comment lint gate clean (`just comment-lint`)
- [x] Coverage maintained (`just coverage-check`): CI checks the floors; the change adds tests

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

**Review Responses:** Design: RR-IGQVL93 RR-G6ZT70J RR-PPK7LOD RR-XZ8BL3C
RR-DJK1RE1 RR-I1K1GZN RR-0DNUF7E RR-QRDMX94. Code: RR-3C56VZ2 RR-QESUNCA
RR-OF30S8V RR-F2B6O7F RR-ME7WWP0 RR-5LHDGL9 RR-U5RW8AU RR-R77BASN RR-70B0LVB
RR-2D9873G

## Acceptance Verification

- [x] Each acceptance criterion tested (reference planning checklist)
- [x] Test evidence documented in implementation checklist

**Acceptance Status:**
1. PASS: TestCompile_Avg loads integer and scaled-decimal avgs; TestCompile_AvgRejects refuses an unscaled decimal without a roll-up scale. 2. PASS: storetest avg and avg_edges on three backends (mean, places, ties, -0, int64 extremes, no value). 3. PASS: TestRollups_Avg and the Require case in avg_edges.

## Documentation (enhancements only)

Skip this section for bugs and internal refactors.

- [x] Docs-checklist created and linked via `has-docs`: DOCS-AAS94M4
- [x] User-facing documentation updated: GUIDE-schema.md and docs/schema.md
- [x] Docs-checklist marked as done

**Docs Checklist:** <!-- e.g., DOCS-xxxx -->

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
