---
id: REV-V8OHLGZ
type: review-checklist
title: 'Review: S3 object storage for attachment bytes (postgres)'
started: "2026-12-04"
completed: "2026-12-04"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Automated Checks

- [x] All tests pass (`just test`): all pass except cmd/rela-desktop (no built SPA in this worktree; unrelated) and two packages that hit the 10m timeout under machine load (httpapi, sqlitestore), which pass when re-run alone. Postgres-tagged suites for pgstore, tenant, appbuild, relaserver, attachment and fsimport pass against PostgreSQL 18; s3blob passes against MinIO.
- [x] Lint clean (`just lint`)
- [x] Comment lint gate clean (`just comment-lint`)
- [x] Coverage maintained (`just coverage-check`): touched packages above their floors in the `just ci` run; s3blob excluded like pgstore because it needs a live server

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

**Review Responses:** RR-9N58SJL, RR-H306446, RR-H3L4XFN, RR-0AJEGO6 (code
review); RR-UHNYLX7, RR-NKD3TYG, RR-RSKWOYS, RR-WILAMBQ (design review).
Deferred minors: GC grace period, batched deletes, SHA-256 upload checksum.

## Acceptance Verification

- [x] Each acceptance criterion tested (reference planning checklist)
- [x] Test evidence documented in implementation checklist

**Acceptance Status:**
1. PASS: TestObjectStorageRoundTrip, TestReattachSwitchesLocation, conformance with object storage.
2. PASS: TestBlobMigrationBothWays, TestMoveToObjectsSkipsRowChangedDuringMove, manual MinIO round trip.
3. PASS: TestBlobGCConcurrentWriters, TestWriterReuploadsObjectCollectedBeforeCommit.
4. PASS: TestObjectIntegrityMismatchIsNotServed, TestMoveToDatabaseRefusesTamperedObject.
5. PASS: go list -deps shows minio only in the postgres build; CI forbid step added.

## Documentation (enhancements only)

Skip this section for bugs and internal refactors.

- [x] Docs-checklist created and linked via `has-docs`
- [x] User-facing documentation updated
- [x] Docs-checklist marked as done

**Docs Checklist:** DOCS-1M0VHU1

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
