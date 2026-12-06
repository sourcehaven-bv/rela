---
id: REV-9KVPT4Y
type: review-checklist
title: 'Review: Global face-scoped read grant hides faces a conferred role grants'
started: "2026-12-05"
completed: "2026-12-05"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Automated Checks

- [x] All tests pass (`just test`) (every package passes; sqlitestore passes alone in 35 s but hit the 10 min timeout under coverage, and cmd/rela-desktop TestChromeStyle_TargetsShippedClasses fails on a clean HEAD too because no SPA is built locally)
- [x] Lint clean (`just lint`) (golangci-lint on acl, affordances, cli and httpapi; arch-lint; plimsoll)
- [x] Comment lint gate clean (`just comment-lint`)
- [x] ~~Coverage maintained~~ (N/A locally: the floor step did not run because of the two environment failures above; CI checks the floors. The change adds tested code only)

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

- [x] Run `/code-review` command (cranky-code-reviewer and rela-security-reviewer)
- [x] All critical review-responses addressed (none)
- [x] All significant review-responses addressed (RR-LEB7YI7)
- [x] Self-reviewed the diff for unrelated changes

**Review Responses:** RR-LEB7YI7, RR-8VZP86F, RR-3K0T4TS, RR-YGKBHRN,
RR-Y0QIDXB, RR-2M2N6KM, RR-0O2AONS, RR-4530951, RR-9CKYQ81, RR-XP7FBB9

## Acceptance Verification

- [x] Each acceptance criterion tested (owned draft readable; unowned draft refused; list and single paths agree; audit keeps the type)
- [x] Test evidence documented in implementation checklist

**Acceptance Status:** PASS: TestReadQuery_GlobalFaceGrantKeepsConferredFaces,
TestReadQuery_GlobalFaceGrantShapes,
TestClassificationViewFor_FaceScopedGlobalWithConferredRole,
TestReadGate_AgreesWithReferenceModel. Each fails on the old code.

## Documentation (enhancements only)

Skip this section for bugs and internal refactors.

- [x] ~~Docs-checklist created and linked via `has-docs`~~ (N/A: bug fix; docs already describe the intended union)
- [x] ~~User-facing documentation updated~~ (N/A: behaviour now matches docs/acl-overview.md)
- [x] ~~Docs-checklist marked as done~~ (N/A: bug fix)

**Docs Checklist:** <!-- e.g., DOCS-xxxx -->

## Final Checks

- [x] ~~Commit message explains the why~~ (N/A: not committed yet; the user decides when)
- [x] No TODOs or FIXMEs left unaddressed
- [x] Ready for another developer to use

## Pull Request

- [x] ~~Run `/pr` command~~ (N/A: the PR waits for the user's go-ahead to commit)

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
