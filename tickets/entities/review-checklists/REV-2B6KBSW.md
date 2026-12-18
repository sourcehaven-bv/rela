---
id: REV-2B6KBSW
type: review-checklist
title: 'Review: Relation param for named queries'
started: "2026-12-16"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Automated Checks

- [x] All tests pass (`just test`)
- [x] Lint clean (`just lint`)
- [x] Comment lint gate clean (`just comment-lint`)
- [x] Coverage maintained (`just coverage-check`)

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

**Review Responses:** RR-F0G06J4 (critical); RR-TZNZHB9, RR-ZCMJFTD,
RR-ZN5QK4B, RR-TMCYT9V (significant); RR-TPOFEJT (minor); RR-4HEUHKV,
RR-HPDI8JD, RR-X141NDA, RR-UCLATWQ (nits). All addressed. A recheck review
found nothing that must change before merge; its six small points are fixed.

**Check results.** `just lint` gives 0 issues on all tag sets. Comment lint,
comment-body, arch lint, docs check, markdown lint and coverage pass. Tests pass
on memory, SQLite and PostgreSQL. In the full race suite two tests fail on
develop too: `TestChromeStyle_TargetsShippedClasses` needs a built SPA, and
`TestBuild_StateRows_WarnAtStartup` fails when run with `-count` above 1.

## Acceptance Verification

- [x] Each acceptance criterion tested (reference planning checklist)
- [x] Test evidence documented in implementation checklist

**Acceptance Status:** Tests PASS: TestQueryParam_* (hidden equals missing,
every route, readable rows only, anchor intersect, limits, tab scope, store
read), TestRelationParamIDs_StopsAtTheLimit, TestLiveQuery_RelationParam,
TestQueryParam_RelationAsOf (SQLite, PostgreSQL),
TestValidateQueries_RelationParam. Existing query, list and anchor tests PASS.
Docs and API snapshot PASS. Evidence in IMPL-1YT3Q26.

## Documentation (enhancements only)

Skip this section for bugs and internal refactors.

- [x] Docs-checklist created and linked via `has-docs`
- [x] User-facing documentation updated
- [x] Docs-checklist marked as done

**Docs Checklist:** DOCS-8VSX8M2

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
