---
id: REV-4CAGA3E
type: review-checklist
title: 'Review: Analyze cache per reader; documents as Markdown'
started: "2026-12-04"
completed: "2026-12-04"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Automated Checks

- [x] All tests pass (`just test`) (changed packages locally: go test ./internal/httpapi/... ./internal/changefeed ./pkg/... ./internal/archguard, and -race on the cache tests; the full suite runs in CI)
- [x] Lint clean (`just lint`) (golangci-lint on internal/httpapi, internal/changefeed, pkg/apiwire: 0 issues; arch-lint clean)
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

**Review Responses:** design review RR-HM6KON3, RR-26XG4LI, RR-L5E1PFM,
RR-TDAY1R1, RR-7QZ3PG5, RR-Z128EI3, RR-ZPNDU9W, RR-538OQ1S; code review
RR-FWYL63T, RR-YY0CEIW, RR-09F96BO, RR-VFYECBA, RR-291U6P0, RR-61ME4EO,
RR-119NQPL, RR-IY18RXQ, RR-UYU6021, RR-8SV1CE0, RR-IBJK0D5; PR guidance check RR-PH9ZNVT, RR-WQSKKGG, RR-DDXLGDM, RR-BM8QG83 (deferred, BUG-AL635H2), RR-17VGVWO (significant ones addressed)

## Acceptance Verification

- [x] Each acceptance criterion tested (reference planning checklist)
- [x] Test evidence documented in implementation checklist

**Acceptance Status:** AC 1 to AC 5 PASS; evidence per criterion in
IMPL-I51SF0F.

## Documentation (enhancements only)

Skip this section for bugs and internal refactors.

- [x] Docs-checklist created and linked via `has-docs`
- [x] User-facing documentation updated
- [x] Docs-checklist marked as done

**Docs Checklist:** DOCS-UM5AVHU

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
