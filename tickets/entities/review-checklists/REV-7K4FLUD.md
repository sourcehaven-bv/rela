---
id: REV-7K4FLUD
type: review-checklist
title: 'Review: Embedded rows v1: rows property kind, validation, search and roll-up'
started: "2026-11-29"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Automated Checks

- [x] All tests pass (`just test`): every package passes except cmd/rela-desktop TestChromeStyle_TargetsShippedClasses, which needs a built SPA and is untouched here
- [x] Lint clean (`just lint`): golangci-lint on every changed package, arch-lint, plimsoll
- [x] Comment lint gate clean (`just comment-lint`)
- [x] Coverage maintained (`just coverage-check`): new code is tested; the run hit the 10m cap in internal/dataentry under load, which passes on its own in 190s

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

- [x] Run `/code-review` command (invokes cranky-code-reviewer agent): cranky and rela-security-reviewer; security found nothing
- [x] All critical review-responses addressed
- [x] All significant review-responses addressed
- [x] Self-reviewed the diff for unrelated changes

**Review Responses:** code review: RR-AD8WUM9, RR-N1MMSNN, RR-SGEKY6T, RR-OOVYJQ6, RR-QAEGZEB, RR-IP4HU9M, RR-LSYI532, RR-T654F3I, all addressed; design review RRs are listed on PLAN-4G71ZZJ.

## Acceptance Verification

- [x] Each acceptance criterion tested (reference planning checklist)
- [x] Test evidence documented in implementation checklist

**Acceptance Status:**
- Schema rows: {max, fields}, key reserved: PASS (TestRowsSchema)
- Write validation, hard structure and soft cells: PASS (TestRowsValue, TestRowsShapeAsWarning, e2e Lua write refused past max)
- Roll-up count and sum, gated on both properties: PASS (TestRowsValue in rollup, TestRollups_Rows, e2e show)
- Search: moved to TKT-7JP7SGJ in planning
- Docs: PASS (GUIDE-metamodel Rows section)

## Documentation (enhancements only)

Skip this section for bugs and internal refactors.

- [x] Docs-checklist created and linked via `has-docs`
- [x] User-facing documentation updated
- [x] Docs-checklist marked as done

**Docs Checklist:** DOCS-O2XNIB7

## Final Checks

- [x] ~~Commit message explains the why~~ (N/A: not committed yet; the user decides when)
- [x] No TODOs or FIXMEs left unaddressed
- [x] Ready for another developer to use

## Pull Request

- [x] ~~Run `/pr`~~ (N/A: runs after done, when the user asks)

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
