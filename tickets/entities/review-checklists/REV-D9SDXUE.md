---
id: REV-D9SDXUE
type: review-checklist
title: 'Review: Give every attachment upload its own object key'
started: "2026-12-09"
completed: "2026-12-09"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Automated Checks

- [x] ~~All tests pass (`just test`)~~ (N/A locally: ran the pgstore, s3blob, s3cfg, tenant and appbuild packages under -race against MinIO and PostgreSQL; the cli failures also occur on develop; CI runs the full suite)
- [x] Lint clean (golangci-lint on pgstore with the postgres tag; arch-lint, comment-body, plimsoll clean)
- [x] Comment lint gate clean (`just comment-lint`)
- [x] ~~Coverage maintained~~ (N/A locally: pgstore coverage is measured in the CI postgres job; the change adds tests for every new path)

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

**Review Responses:** design review 1 critical, 2 significant, 3 minor, 1 nit;
code and security reviews 3 significant, 6 minor, 1 nit. All addressed except
one minor deferred (a read racing a replace and a collection, pre-existing).

## Acceptance Verification

- [x] Each acceptance criterion tested (reference planning checklist)
- [x] Test evidence documented in implementation checklist

**Acceptance Status:** 1 PASS (TestObjectStorageRoundTrip). 2 PASS
(TestWriterNeverRewritesAKey). 3 PASS (TestCollectGarbageJudgesEachKey). 4 PASS
(TestConcurrentLateDeleteRemovesOnlyDeadKeys, mutation-checked). 5 PASS
(TestBlobMigrationBothWays, TestS3MigrationAndGarbageCollection,
TestOlderBinaryWritesClearObjectGen).

## Documentation (enhancements only)

Skip this section for bugs and internal refactors.

- [x] Docs-checklist created and linked via `has-docs`
- [x] User-facing documentation updated
- [x] Docs-checklist marked as done

**Docs Checklist:** DOCS-F7HSZHQ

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
