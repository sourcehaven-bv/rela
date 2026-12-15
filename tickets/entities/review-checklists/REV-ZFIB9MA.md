---
id: REV-ZFIB9MA
type: review-checklist
title: 'Review: Case-only rename deletes the entity file on a case-insensitive disk'
started: "2026-12-15"
completed: "2026-12-15"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Automated Checks

- [x] ~~All tests pass (`just test`)~~ (N/A locally: machine heavily loaded; ran storage, fsstore, storetest, memstore and sqlitestore conformance; CI runs the full suite)
- [x] Lint clean (golangci-lint on the changed packages, plimsoll, arch-lint)
- [x] Comment lint gate clean (`just comment-lint`, `just comment-body`)
- [x] ~~Coverage maintained (`just coverage-check`)~~ (N/A locally: new code is covered by new tests; CI enforces the floors)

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

**Review Responses:** RR-31WRPWW, RR-68CGI6G, RR-7T4LJO4, RR-K2FLIU8,
RR-O4SW2I3, RR-OJ9FYY1, RR-Z9MQGWK

## Acceptance Verification

- [x] Each acceptance criterion tested (bug analysis checklist; no planning checklist for bugs)
- [x] Test evidence documented in implementation checklist

**Acceptance Status:**
- Case-only rename keeps entity, faces, relations and attachments: PASS (TestRenameFamily_CaseOnly_KeepsFiles, fake and real macOS directory).
- Fails on Linux with the old code: PASS (fake-based tests and TestConformance_CaseInsensitiveDisk fail on the old code).
- Case-only renames still allowed: PASS (RenameToOwnCaseVariantIsAllowed on all backends).
- File never missing: PASS (rename then rewrite; rename back on failed write).

## Documentation (enhancements only)

Skip this section for bugs and internal refactors.

- [x] ~~Docs-checklist created and linked via `has-docs`~~ (N/A: bug fix)
- [x] ~~User-facing documentation updated~~ (N/A: no documented behaviour changes)
- [x] ~~Docs-checklist marked as done~~ (N/A: bug fix)

**Docs Checklist:** <!-- e.g., DOCS-xxxx -->

## Final Checks

- [x] Commit message explains the why, not just what
- [x] No TODOs or FIXMEs left unaddressed
- [x] Ready for another developer to use

## Pull Request

- [x] ~~Run `/pr` command to create PR and monitor CI~~ (N/A here: PR is opened after the ticket is done)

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
