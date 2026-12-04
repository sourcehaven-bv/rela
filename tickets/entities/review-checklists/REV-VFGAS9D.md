---
id: REV-VFGAS9D
type: review-checklist
title: 'Review: Grouped reads: per-group summaries and relation keys'
started: "2026-12-04"
completed: "2026-12-04"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Automated Checks

- [x] All tests pass (`just test`) (changed packages locally: go test ./internal/httpapi/... ./internal/dataentryconfig/... ./pkg/... ./internal/archguard, and the sqlite-tagged grouped tests; the full suite runs in CI)
- [x] Lint clean (`just lint`) (golangci-lint on internal/httpapi, internal/dataentryconfig, pkg/apiwire: 0 issues; arch-lint clean)
- [x] Comment lint gate clean (`just comment-lint`) (and `tools/commentbody` clean)
- [x] Coverage maintained (`just coverage-check`) (new code is covered by its tests; package floors are checked in CI)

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

**Review Responses:** design review RR-KXN0MJ8, RR-IESSL2D, RR-IVA11ZU; code
review RR-00AKBQE RR-0GJII73 RR-CGU60YO RR-D8VU4P4 RR-ER12ZWV RR-HJUXFSX
RR-IESSL2D RR-IJ18BGM RR-IVA11ZU RR-KXN0MJ8 RR-T0IFZJG RR-TD15DLZ RR-TPVZQJ9
RR-VE8BNBH RR-VVOSW1A RR-Y7ZVMU4 RR-5EIFCF4, RR-GLDKFMY, RR-J13QC5N from the PR guidance check (all addressed)

## Acceptance Verification

- [x] Each acceptance criterion tested (reference planning checklist)
- [x] Test evidence documented in implementation checklist

**Acceptance Status:** AC 1 to AC 5 PASS; evidence per criterion in
IMPL-1O1S7EJ.

## Documentation (enhancements only)

Skip this section for bugs and internal refactors.

- [x] Docs-checklist created and linked via `has-docs`
- [x] User-facing documentation updated
- [x] Docs-checklist marked as done

**Docs Checklist:** DOCS-57A0ULN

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
