---
id: REV-UGGQXFM
type: review-checklist
title: 'Review: Changeset store for proposals'
started: "2026-12-12"
completed: "2026-12-12"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Automated Checks

- [x] All tests pass (`just test`) (proposals, kvproposals and pgproposals under -race against PostgreSQL 18; pgstore migration tests; `go build ./...`; the full suite runs in CI)
- [x] Lint clean (`just lint`) (golangci-lint on the changed packages: 0 issues; arch-lint, plimsoll and commentbody clean)
- [x] Comment lint gate clean (`just comment-lint`)
- [x] Coverage maintained (`just coverage-check`) (proposals 90.1%, kvproposals 91.1%; pgproposals and proposalstest excluded like other pg-only and suite packages)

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

- [x] Run `/code-review` command (invokes cranky-code-reviewer agent) (cranky and rela-security reviewers)
- [x] All critical review-responses addressed (none critical)
- [x] All significant review-responses addressed
- [x] Self-reviewed the diff for unrelated changes

**Review Responses:** RR-38XGIPJ RR-6HCKDH0 RR-6Q58SZG RR-CKPWM9Q RR-EH4GOQY
RR-FSAC148 RR-FUUVOOP RR-IA8PI26 RR-LBA51VF RR-LJI6NF0 RR-NAQPPNT RR-R8TZ5KQ
RR-S5PIQIV RR-SASL4CD RR-WSTSOSF

## Acceptance Verification

- [x] Each acceptance criterion tested (reference planning checklist)
- [x] Test evidence documented in implementation checklist

**Acceptance Status:** AC1-6 PASS: RunAll (1, 2, 5), RunConcurrency (3, 4),
TestSchemaIsolation (6), on KV and postgres.

## Documentation (enhancements only)

Skip this section for bugs and internal refactors.

- [x] ~~Docs-checklist created and linked via `has-docs`~~ (N/A: internal store with no user-facing surface; docs come with TKT-45J3MAF and TKT-31MK2KR)
- [x] ~~User-facing documentation updated~~ (N/A: no user-facing change)
- [x] ~~Docs-checklist marked as done~~ (N/A: no docs checklist)

**Docs Checklist:** none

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
