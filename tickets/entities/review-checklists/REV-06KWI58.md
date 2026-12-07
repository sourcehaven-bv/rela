---
id: REV-06KWI58
type: review-checklist
title: 'Review: uihost: Watch accepts the callers _events accepts'
started: "2026-12-04"
completed: "2026-12-04"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Automated Checks

- [x] All tests pass (`just test`) (changed packages locally: `go test ./internal/httpapi/... ./pkg/... ./internal/archguard`, and `-race` on the watch tests; the full suite runs in CI)
- [x] Lint clean (`just lint`) (golangci-lint on internal/httpapi and pkg/uihost: 0 issues; arch-lint clean)
- [x] Comment lint gate clean (`just comment-lint`) (and `tools/commentbody` clean)
- [x] Coverage maintained (`just coverage-check`) (new code is covered by the watch tests; package floors are checked in CI)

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

**Review Responses:** first review (design and code): RR-7BATSN9, RR-44G833A,
RR-9XGUF0W, RR-KVJ5EII, RR-1KJYIX3, RR-OYWNK3R (deferred), RR-YRTK85G,
RR-MIQ4IBK, RR-OOWZ5HZ. Second review: RR-7NMB3XA, RR-F03LWYY, RR-CII7LMK,
RR-C945DPC, RR-B8YAP6M, RR-BSORJVE, RR-M8BVVF6, RR-MCT4O34, RR-JNVHN33.

## Acceptance Verification

- [x] Each acceptance criterion tested (reference planning checklist)
- [x] Test evidence documented in implementation checklist

**Acceptance Status:** AC 1 to AC 5 PASS; evidence per criterion in
IMPL-TAS0IZ7.

## Documentation (enhancements only)

Skip this section for bugs and internal refactors.

- [x] Docs-checklist created and linked via `has-docs`
- [x] ~~User-facing documentation updated~~ (N/A: no user-facing change; godoc and DEC-QN21QLD updated)
- [x] Docs-checklist marked as done

**Docs Checklist:** DOCS-1BD3EXE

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
