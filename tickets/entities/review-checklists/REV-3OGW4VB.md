---
id: REV-3OGW4VB
type: review-checklist
title: 'Review: Harden S3 attachment GC and uploads'
started: "2026-12-07"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Automated Checks

- [x] ~~All tests pass (`just test`)~~ (N/A locally: ran s3blob, s3cfg, pgstore blob/S3/GC tests, tenant and cli against MinIO and PostgreSQL; CI runs the full suite)
- [x] Lint clean (golangci-lint on s3blob, pgstore, cli with and without the postgres tag; arch-lint, comment-body clean)
- [x] Comment lint gate clean (`just comment-lint`)
- [x] Coverage maintained (s3blob 78.9% against the 71% floor)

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

**Review Responses:** 2 significant, 7 minor, 2 nit from the code and security reviews; all addressed except one minor deferred (delete landing after a timed-out request, pre-existing) and one nit wont-fix.

## Acceptance Verification

- [x] Each acceptance criterion tested (reference planning checklist)
- [x] Test evidence documented in implementation checklist

**Acceptance Status:** 1 PASS (TestCollectGarbageLeavesRecentObjects, s3cfg tests). 2 PASS (TestCollectGarbageBatchesAndSkipsLockedObjects, TestCollectGarbageFailedDeleteKeepsWritersSafe, TestClientChecksumBatchDeleteAndAge, erase in TestS3MigrationAndGarbageCollection). 3 PASS (wrong SHA-256 refused by MinIO; TestPutSignsTheSHA256OfTheBytes fails with an unsigned payload).

## Documentation (enhancements only)

Skip this section for bugs and internal refactors.

- [x] Docs-checklist created and linked via `has-docs`
- [x] User-facing documentation updated
- [x] Docs-checklist marked as done

**Docs Checklist:** DOCS-1LHBSPW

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
