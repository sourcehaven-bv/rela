---
id: PLAN-MABBSP1
type: planning-checklist
title: 'Planning: Harden S3 attachment GC and uploads'
started: "2026-12-07"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Understanding

- [x] Problem/requirements clearly understood
- [x] Scope defined (what's in/out documented below)
- [x] Acceptance criteria documented with specific test scenarios

**Scope:** In: a minimum object age for garbage collection (CLI flag and
server sweep), multi-object deletes in garbage collection and tenant erase,
a server-verified SHA-256 on every upload. Out: changes to the writer lock
protocol, multipart uploads.

**Acceptance Criteria:**
1. `rela db blobs gc --min-age` and `RELA_S3_GC_MIN_AGE` (default 1h) keep objects modified more recently than the age; an unreferenced older object is deleted.
2. Garbage collection deletes in batches with one multi-object request per batch, skips objects a writer holds locked, and reports them; tenant erase deletes with multi-object requests.
3. Every upload carries its SHA-256 as the signed payload hash, so the server rejects bytes that do not match; a wrong hash fails the upload.

## Research

- [x] ~~For larger features: run `/research` to create a structured research doc~~ (N/A: three small hardening items)
- [x] Searched for existing libraries that solve this problem
- [x] Checked codebase for similar patterns or reusable code
- [x] Looked for reference implementations in other projects
- [x] Reviewed relevant rela concepts for prior art

**Research Doc:** N/A

**Existing Solutions:** minio-go provides `RemoveObjects` (S3
DeleteObjects, up to 1000 keys) and `Core.PutObject`, which takes the payload
SHA-256 for the SigV4 signature. `x-amz-checksum-sha256` through
`PutObjectOptions.Checksum` needs a client with trailing headers (aws-chunked
uploads) and turns Content-MD5 off; not every S3-compatible server accepts
trailers, while every SigV4 server checks a signed payload hash.

## Approach

- [x] Technical approach chosen and documented
- [x] Approach builds on existing patterns (not reinventing)
- [x] Alternatives considered (document why rejected)
- [x] Dependencies identified (packages, APIs, types)

**Technical Approach:** `s3blob.Client.Put` sends Content-MD5 and the
SHA-256 as `X-Amz-Content-Sha256` through `Core.PutObject` with
`DisableContentSha256`, so plain HTTP signs the same hash. `List` takes a
`before` time and yields only keys modified earlier (zero: all). New
`DeleteMany` removes up to 1000 keys per request and reports the first
failure. `CollectGarbage` takes `BlobGCOptions{DryRun, MinAge}`; it lists
keys older than now minus the age, then per batch of 100 opens one
transaction, takes the exclusive object locks with
`pg_try_advisory_xact_lock` (a held lock means a writer is at work: skip
and count as busy), selects the locked hashes no row names, deletes them in
one request and commits. `EraseSchemaObjects` deletes with `DeleteMany`.
`s3cfg` reads `RELA_S3_GC_MIN_AGE`. Alternatives rejected:
`x-amz-checksum-sha256` (needs trailers, see above); blocking locks per
batch (a writer holding two object locks in one transaction could deadlock
with a batch; try-lock never waits); a HEAD per candidate for its age (the
listing already returns it).

**Files to modify:** internal/s3blob/s3blob.go, internal/s3blob/s3cfg/s3cfg.go,
internal/store/pgstore/blob.go, internal/store/pgstore/blobmaint.go,
internal/appbuild/appbuild_postgres.go, internal/cli/db.go,
internal/cli/db_blobs_postgres.go, the tests next to each, and the
attachment storage guide.

## Security Considerations

- [x] Input sources identified (user input, config, external APIs)
- [x] Input validation approach defined (allowlist preferred over blocklist)
- [x] Security-sensitive operations identified (file access, auth, crypto)
- [x] Error handling doesn't leak sensitive information

**Input Sources & Validation:** Operator input only: the `--min-age` flag and
`RELA_S3_GC_MIN_AGE`, parsed as non-negative durations. Keys passed to
`DeleteMany` go through the same key allowlist as every other call.

**Security-Sensitive Operations:** Threat model. (1) Deleting bytes a row
still names: prevented by the existing exclusive object lock plus the
reference check in the same transaction; the grace period adds margin for a
writer between upload and commit and for clock skew. (2) A batch deleting
outside the schema's scope: keys are built from the scope prefix and hashes
parsed from it, as before. (3) Partial batch failure: the transaction rolls
back; deleted objects were unreferenced, the rest stay for the next run.
(4) Integrity in transit: the server verifies SHA-256 and MD5; reads still
verify the hash. Errors name keys (content hashes), never bytes or
credentials.

## Test Plan

- [x] Test scenarios documented for each acceptance criterion
- [x] Edge cases identified and documented
- [x] Negative test cases defined (invalid input, error conditions)
- [x] Integration test approach defined (not just unit tests)

**Test Scenarios:** pgstore fake-store tests for the age filter, batching
over more than one batch, busy objects and dry run; s3blob tests against
MinIO for `List` with `before`, `DeleteMany` and the checksum; the pgstore
MinIO test for collection and erase end to end; s3cfg parsing.

**Edge Cases:** Empty batch, exactly one full batch, a key listed twice, min
age 0, an object a writer holds locked.

**Negative Tests:** A wrong SHA-256 fails the upload; an invalid key fails
`DeleteMany` before any request; a negative or malformed min age is refused.

## Risk Assessment

- [x] Technical risks assessed with mitigations
- [x] Security risks assessed (see Security Considerations)
- [x] Effort estimated (xs/s/m/l/xl)

**Risks:** A batch holds up to 100 object locks while one delete request
runs; a writer on one of those hashes waits up to the I/O timeout. The batch
size and the timeout bound it. A server that ignores the signed payload hash
gains nothing but loses nothing. Effort: m.

## Documentation Planning

For enhancements: identify what documentation needs updating.

- [x] User-facing docs identified (skip if internal refactor)
- [x] Docs-checklist will be created when entering implementation

**Documentation Impact:** Attachment storage section of the PostgreSQL guide
in docs-project: `--min-age`, `RELA_S3_GC_MIN_AGE`.

## Design Review

- [x] Run `/design-review` before starting implementation
- [x] All critical/significant findings addressed in plan

**Design Review Findings:** Significant: blocking locks over a batch could
deadlock with a writer holding two object locks; addressed with try-locks.
Minor: clock skew between the bucket and rela; the default age of one hour
is far above any sane skew. Minor: the HTTP path signs a streaming hash and
would ignore the supplied one; addressed with `DisableContentSha256`.
