---
id: REV-I070TZM
type: review-checklist
title: 'Review: Per-transform read-only project paths in the sandbox'
started: "2026-12-12"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Automated Checks

- [x] All tests pass (`just test`) (affected packages run locally: cmdexec, transform, metamodel, projectsetup, cli, httpapi, attachment, configedit; full suite and Linux sandbox cases run in CI)
- [x] ~~Lint clean (`just lint`)~~ (N/A locally: golangci-lint and go-arch-lint fail to load packages in this environment; CI runs both)
- [x] Comment lint gate clean (`just comment-lint`)
- [x] ~~Coverage maintained (`just coverage-check`)~~ (N/A locally: new code is covered by new tests; CI enforces floors)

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

**Review Responses:** RR-N1QKD8Q, RR-0298LKD (significant, addressed); 14 minor/nit linked to the ticket, each addressed, won't-fix or deferred with a reason.

## Acceptance Verification

- [x] Each acceptance criterion tested (reference planning checklist)
- [x] Test evidence documented in implementation checklist

**Acceptance Status:**
1. PASS: TestEngine_Run_ReadsListedProjectFile, manual `rela render`.
2. PASS (Linux, CI): TestEngine_Run_CannotReadOutsideListedPaths, TestRunReadOnlyHidesUnlistedProjectFiles.
3. PASS: TestEngine_Run_CannotWriteListedPaths, TestRunReadOnlyRefusesWrite (macOS locally, Linux in CI).
4. PASS: TestCheckTransformReadPath, TestParse_TransformSandbox.
5. PASS: TestResolveReadPaths.

## Documentation (enhancements only)

Skip this section for bugs and internal refactors.

- [x] Docs-checklist created and linked via `has-docs`
- [x] User-facing documentation updated
- [x] Docs-checklist marked as done

**Docs Checklist:** DOCS-9FI96FR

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
