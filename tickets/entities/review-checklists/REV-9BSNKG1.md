---
id: REV-9BSNKG1
type: review-checklist
title: 'Review: Cardinality finding names an inverse id without its relation'
started: "2026-12-12"
completed: "2026-12-12"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Automated Checks

- [x] All tests pass (`just test`) (schema, analysis, mcp, cli, httpapi; full suite runs in CI)
- [x] Lint clean (`just lint`) (golangci-lint on the changed packages)
- [x] Comment lint gate clean (`just comment-lint`) (comment-body gate)
- [x] ~~Coverage maintained (`just coverage-check`)~~ (N/A locally: machine load too high; CI enforces the floors)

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
- [x] All critical review-responses addressed (none)
- [x] All significant review-responses addressed (none)
- [x] Self-reviewed the diff for unrelated changes

**Review Responses:** RR-2GPJACX, RR-TTN096Y, RR-62TYXIU, RR-A5ZF6LT (minor,
addressed); RR-CYSUQYD (minor, deferred); RR-M6MK8Q4 (nit, addressed);
RR-5DP4VRK (nit, wont-fix). Security review: no findings.

## Acceptance Verification

- [x] Each acceptance criterion tested (reference planning checklist)
- [x] Test evidence documented in implementation checklist

**Acceptance Status:**

- Inverse finding names the declaring relation: PASS (TestCardinalityViolationMessage, manual `analyze cardinality`).
- RelationType is the declaring relation, Inverse separate, in CLI JSON and MCP: PASS (TestCheckCardinality_OrderingAndLabels, TestHandleAnalyzeCardinality_IncomingUsesInverseLabel).

## Documentation (enhancements only)

Skip this section for bugs and internal refactors.

- [x] ~~Docs-checklist created and linked via `has-docs`~~ (N/A: bug)
- [x] User-facing documentation updated (GUIDE-schema, SCN-course-curriculum)
- [x] ~~Docs-checklist marked as done~~ (N/A: bug)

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
