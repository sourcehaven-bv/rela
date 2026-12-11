---
id: PLAN-DBSUUPN
type: planning-checklist
title: 'Planning: Give every attachment upload its own object key'
started: "2026-12-09"
completed: "2026-12-09"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Understanding

- [x] Problem/requirements clearly understood
- [x] Scope defined (what's in/out documented below)
- [x] Acceptance criteria documented with specific test scenarios

**Scope:** In: per-upload object keys for attachments in object storage (writer,
migration to objects, garbage collection, reads) and a schema migration that
adds `attachments.object_gen`. Out: detecting rows whose object is missing
(TKT-FTIVCM6); rewriting legacy objects to new keys.

**Acceptance Criteria:**
1. A new attachment upload stores its bytes under `<prefix><hash>.<gen>` and the row records `object_gen`; reading it returns the bytes.
2. A second attachment with the same bytes reuses the first row's key when that object exists with the right size; when it is missing, the writer uploads under a new `gen` and never writes the old key.
3. Garbage collection deletes an unreferenced `<hash>.<gen>` key while another row still names `<hash>.<other gen>`, and keeps every named key; legacy `<hash>` keys are judged by rows with `object_gen` NULL.
4. A delete that lands after the collector released its locks removes no object a committed row names (test with a store that delays the delete).
5. Legacy rows (`object_gen` NULL) keep reading their legacy key; `db blobs migrate --to s3` writes new keys; `--to db` clears `object_gen`.

## Research

- [x] ~~For larger features: run `/research` to create a structured research doc~~ (N/A: the options were compared in the ticket discussion)
- [x] Searched for existing libraries that solve this problem
- [x] Checked codebase for similar patterns or reusable code
- [x] Looked for reference implementations in other projects
- [x] Reviewed relevant rela concepts for prior art

**Research Doc:** N/A

**Existing Solutions:** S3 bucket versioning with deletes by version id gives
the same property but needs operator setup and a lifecycle rule, and
S3-compatible servers differ. Systems such as git-lfs and restic name objects by
content and avoid the race by never deleting while a writer may reuse; rela
deletes online, so a write-once key is the simpler guarantee. The lock and batch
code in `internal/store/pgstore/blob.go` and `blobmaint.go` is reused unchanged
in shape.

## Approach

- [x] Technical approach chosen and documented
- [x] Approach builds on existing patterns (not reinventing)
- [x] Alternatives considered (document why rejected)
- [x] Dependencies identified (packages, APIs, types)

**Technical Approach:**
- Migration 0055 adds `object_gen TEXT NULL` with a NOT VALID check: NULL
when `object_sha256` is NULL, else NULL or `^[0-9a-f]{32}$`.
- An object's name is `<hash>` (legacy) or `<hash>.<gen>`. `objectScope.key`
takes the hash and the gen. `parseObjectKey` accepts both forms only.
- New `placeObject(ctx, tx, store, scope, sum, data) (gen *string, err)`,
called under the shared object lock inside the write transaction: it selects the
`object_gen` of one row that names `sum`; when one exists and `Size` matches, it
returns that gen; otherwise it uploads under a new random gen and returns it. It
never uploads to a key that was used before.
- `attach` takes the lock, calls `placeObject`, then upserts the row with
`object_gen`. The upload moves inside the transaction (under the lock), so the
collector cannot judge the new key before the row commits.
- `rowToObject` does the same; `rowToDatabase` and the bytes upsert set
`object_gen` NULL; reads pass the row's gen to `readObject`.
- Garbage collection works on names: the unreferenced check matches
`object_sha256 = split_part(name,'.',1) AND object_gen IS NOT DISTINCT FROM
nullif(split_part(name,'.',2),'')`; the lock key is built from the hash part, so
writers and the collector still meet on one lock per hash.
- Alternatives rejected: retry the delete under the lock (narrows the
window, does not close it); bucket versioning (operator setup, uneven S3
support); uploading the new key before the lock (a delete issued before the
writer locks could still land after its commit when the minimum age is 0).

**Change after review:** the code and security reviews found that the upload
inside the transaction holds a pool connection, and that reuse leaks timing and
can race old writers on legacy keys. The final design drops reuse and reserves
each key in `attachment_object_reservations` before an upload with no
transaction open (see RR-REFNTE9).

**Files to modify:**
`internal/store/pgstore/migrations/0055_attachment_object_gen.sql`,
`internal/store/pgstore/blob.go`, `attachment.go`, `blobmaint.go`,
`blob_test.go`, `blob_s3_test.go`, the postgres guide in `docs-project/`.

## Security Considerations

- [x] Input sources identified (user input, config, external APIs)
- [x] Input validation approach defined (allowlist preferred over blocklist)
- [x] Security-sensitive operations identified (file access, auth, crypto)
- [x] Error handling doesn't leak sensitive information

**Input Sources & Validation:**
- `gen` comes from `crypto/rand` on the server, never from a request. A
value read back from the database is checked against `^[0-9a-f]{32}$` before it
is used in a key, as the hash already is, and the database check constraint
rejects any other value. A row with a bad gen fails to read; it cannot address
another key.
- Listed keys are parsed with an allowlist regex; any other key under the
prefix counts as foreign and is never deleted.

**Security-Sensitive Operations:**
- Deleting objects: still only under the exclusive per-hash lock, only
names that no row names. Threat model: (1) data loss through a late delete,
closed by write-once keys; (2) a tampered row steering reads or deletes to
another tenant's key, prevented by the gen and hash allowlists and the
per-schema scope prefix; (3) resource use: dedupe is skipped for concurrent
first uploads of the same bytes and after a missing object, which costs storage
only until garbage collection; an upload now holds a pool connection and an open
transaction, bounded by `blobTxIOTimeout`.
- Errors keep the existing wording; keys and hashes are not secrets.

## Test Plan

- [x] Test scenarios documented for each acceptance criterion
- [x] Edge cases identified and documented
- [x] Negative test cases defined (invalid input, error conditions)
- [x] Integration test approach defined (not just unit tests)

**Test Scenarios:**
1. AC1: write, read back, check the stored key has a gen (fake store and MinIO).
2. AC2: two rows with the same bytes share a key; delete the object from the fake, write a third row: a new key appears, the old key gets no Put.
3. AC3: one hash with a dead gen key and a live one; gc deletes only the dead one; a legacy key with a NULL-gen row survives.
4. AC4: a fake whose DeleteMany returns a timeout and applies the delete later; after a writer commits the same bytes, apply the delayed delete; the row still reads.
5. AC5: migrate to s3 and back with gens; a hand-inserted legacy row reads its legacy key.

**Edge Cases:** two writers of the same new bytes at once (two gens, both kept);
a row whose gen is invalid (read fails with an error); an object reused while
its size differs (new gen); gc dry run with gen keys.

**Negative Tests:** a bad gen in the database is refused by the check
constraint; a key `<hash>.<bad>` is counted as foreign.

## Risk Assessment

- [x] Technical risks assessed with mitigations
- [x] Security risks assessed (see Security Considerations)
- [x] Effort estimated (xs/s/m/l/xl)

**Risks:**
- Rolling upgrade: an old binary reads a gen row through the legacy key
and fails when no legacy object exists. Mitigation: documented in the migration
and the guide (as for 0054); the old collector counts gen keys as foreign and
never deletes them.
- Uploads hold a transaction open. Mitigation: bounded by the existing
timeout; only the advisory lock is held during the upload, which blocks only the
collector for that hash.
- Effort: m.

## Documentation Planning

- [x] User-facing docs identified (skip if internal refactor)
- [x] Docs-checklist will be created when entering implementation

**Documentation Impact:** the postgres guide (object keys, garbage collection,
rolling upgrade note).

## Design Review

- [x] Run `/design-review` before starting implementation
- [x] All critical/significant findings addressed in plan

**Design Review Findings:** RR-RDL1ONK (critical, trigger for old writers),
RR-4LQ4VHQ, RR-31OXDW0 (significant), RR-5B4LUKK, RR-7D5Y1WB, RR-2XBF2MN
(minor), RR-W7GLZ4A (nit). All addressed.
