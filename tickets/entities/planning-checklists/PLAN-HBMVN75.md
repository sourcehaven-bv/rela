---
id: PLAN-HBMVN75
type: planning-checklist
title: 'Planning: S3 object storage for attachment bytes (postgres)'
started: "2026-12-04"
completed: "2026-12-04"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Understanding

- [x] Problem/requirements clearly understood
- [x] Scope defined (what's in/out documented below)
- [x] Acceptance criteria documented with specific test scenarios

**Scope:** In: object storage for attachment bytes on the postgres build, reads
from both locations, `rela db blobs status|migrate|gc`, tenant erase of objects.
Out: fs/sqlite S3, scheduled in-process GC, GC grace period, batched deletes,
presigned URLs.

**Acceptance Criteria:**
1. Uploads go to S3 when `RELA_S3_BUCKET` is set; table rows stay readable (TestObjectStorageRoundTrip, TestReattachSwitchesLocation).
2. Migration both ways is resumable and skips changed rows (TestBlobMigrationBothWays, TestMoveToObjectsSkipsRowChangedDuringMove).
3. GC never deletes an object a committed row names (TestBlobGCConcurrentWriters, TestWriterReuploadsObjectCollectedBeforeCommit).
4. Tampered objects are never served (TestObjectIntegrityMismatchIsNotServed, TestMoveToDatabaseRefusesTamperedObject).
5. S3 client links only into the postgres build (CI forbid step, arch-lint vendor rule).

## Research

- [x] ~~For larger features: run `/research` to create a structured research doc~~ (N/A: design doc plus two design reviews covered the options)
- [x] Searched for existing libraries that solve this problem
- [x] Checked codebase for similar patterns or reusable code
- [x] ~~Looked for reference implementations in other projects~~ (N/A: content-addressed blob storage with refcount GC is a standard pattern)
- [x] Reviewed relevant rela concepts for prior art

**Research Doc:** N/A

**Existing Solutions:**
- minio-go/v7: one module, works with any S3-compatible server; chosen over aws-sdk-go-v2 (many modules).
- Patterns reused: env-only DSN handling (appbuild.resolveDatabaseURL), MigrateDSN-style CLI entry points, advisory lock classes (keyedlock.go), consumer-side interfaces.

## Approach

- [x] Technical approach chosen and documented
- [x] Approach builds on existing patterns (not reinventing)
- [x] Alternatives considered (document why rejected)
- [x] Dependencies identified (packages, APIs, types)

**Technical Approach:** Row stays source of truth; `bytes` NULL plus
`object_sha256/object_size` for object rows. Content-addressed keys per
database and schema: `<prefix>/<scope id>/<schema>/sha256/<hash>`, where the
scope id is a random UUID each schema gets from migration 0054.
Writer: PUT, tx with shared per-object advisory lock, upsert, HEAD and re-PUT if
missing, commit. GC: exclusive lock per object, delete if no row names it.
Alternatives rejected: a `location` column (duplicates bytes IS NULL), per-row
keys (rename would copy objects), deleting objects on the write path (not
transactional).

**Files to modify:** internal/s3blob/**,
internal/store/pgstore/{blob,blobmaint,attachment,pgstore,tx}.go, migration
0054, internal/appbuild/appbuild{,_postgres}.go, internal/cli/db*.go,
internal/tenant/erase*.go, provision_postgres.go, .go-arch-lint.yml, ci.yml,
PostgreSQL guide.

## Security Considerations

- [x] Input sources identified (user input, config, external APIs)
- [x] Input validation approach defined (allowlist preferred over blocklist)
- [x] Security-sensitive operations identified (file access, auth, crypto)
- [x] Error handling doesn't leak sensitive information

**Input Sources & Validation:** Env config: allowlist regex for prefix, no
scheme in endpoint, both-or-neither credentials, no `.`/`..` segments. Object
keys: allowlist regex plus dot-segment check. Schema name: `[A-Za-z0-9_]+`.
Object content: SHA-256 verified on read.

**Security-Sensitive Operations:** Credentials env-only, omitted from
String/LogValue. Tenant isolation through per-schema prefixes with trailing
slash and key re-parsing in GC. Erasure deletes objects under the tenant lock
before drop; refuses without object storage. Versioned buckets refused.
Environment separation: each database needs its own bucket or prefix,
documented in the guide. The scope id keeps two databases that share one
apart, so neither GC deletes the other's objects. A restored copy keeps the
original's scope id, so the guide forbids it the original's bucket and prefix.

## Test Plan

- [x] Test scenarios documented for each acceptance criterion
- [x] Edge cases identified and documented
- [x] Negative test cases defined (invalid input, error conditions)
- [x] Integration test approach defined (not just unit tests)

**Test Scenarios:** see acceptance criteria; storetest attachment conformance
runs with object storage.

**Edge Cases:** dedupe of equal bytes, re-attach switching location, writes
inside Tx, prefix overlap between schemas (`acme` vs `acme_eu`), another
database's scope id under the same prefix, foreign keys in
the prefix, concurrent writers and GC.

**Negative Tests:** object row without object storage, tampered object, invalid
config, invalid keys, missing/versioned bucket, erase without object storage.

## Risk Assessment

- [x] Technical risks assessed with mitigations
- [x] Security risks assessed (see Security Considerations)
- [x] Effort estimated (xs/s/m/l/xl)

**Risks:** Old binaries read object rows as empty: documented upgrade order.
Restored backups may name GC'd objects: documented. S3 I/O inside a tx
(HEAD/re-PUT) bounded by a 2-minute timeout. Effort: l.

## Documentation Planning

- [x] User-facing docs identified (skip if internal refactor)
- [x] Docs-checklist will be created when entering implementation

**Documentation Impact:**
- [x] docs/postgres-backend.md (via docs-project GUIDE-postgres-backend): new "Attachment storage" section, tenant erase note.

## Design Review

- [x] Run `/design-review` before starting implementation
- [x] All critical/significant findings addressed in plan

**Design Review Findings:** RR-UHNYLX7, RR-NKD3TYG, RR-RSKWOYS, RR-WILAMBQ
