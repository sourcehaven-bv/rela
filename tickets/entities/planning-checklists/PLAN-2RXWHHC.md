---
id: PLAN-2RXWHHC
type: planning-checklist
title: 'Planning: Run s3blob integration tests against MinIO in CI'
started: "2026-12-07"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Understanding

- [x] Problem/requirements clearly understood
- [x] Scope defined (what's in/out documented below)
- [x] Acceptance criteria documented with specific test scenarios

**Scope:** In: start an S3-compatible server in CI, run the s3blob tests and
pgstore tests through the real `s3blob.Client`, replace the s3blob coverage
exclusion with a floor. Out: the hardening items in TKT-VCE30IJ.

**Acceptance Criteria:**
1. The Test job runs the s3blob tests without skipping; a missing server fails them (`RELA_TEST_S3_REQUIRED`).
2. The pgstore-rest part of the Postgres Backend job runs `TestS3*`, and a skip fails the step; the s3blob suite runs in the Test job (criterion 1).
3. `.testcoverage.yml` no longer excludes s3blob and sets a floor below the measured 76%.

## Research

- [x] ~~For larger features: run `/research` to create a structured research doc~~ (N/A: CI change)
- [x] Searched for existing libraries that solve this problem
- [x] Checked codebase for similar patterns or reusable code
- [x] Looked for reference implementations in other projects
- [x] Reviewed relevant rela concepts for prior art

**Research Doc:** N/A

**Existing Solutions:** MinIO no longer publishes images (`minio/minio`
needs authentication) or binaries (dl.min.io returns 410); `bitnamilegacy/minio`
is unmaintained. Building the tagged release with `go install` is verified by
go.sum and the checksum database. The skip-is-failure pattern follows
`RELA_TEST_DATABASE_REQUIRED` and the `--- SKIP` greps in the Postgres Backend
job; the test kit follows the other `*test` packages.

## Approach

- [x] Technical approach chosen and documented
- [x] Approach builds on existing patterns (not reinventing)
- [x] Alternatives considered (document why rejected)
- [x] Dependencies identified (packages, APIs, types)

**Technical Approach:** Composite action `.github/actions/minio` builds MinIO
(cached by version), starts it on 127.0.0.1:9000 and exports `RELA_TEST_S3_*`.
New `internal/s3blob/s3blobtest` holds the config, bucket and client helpers;
`s3blob_test.go` moves to the external test package; `pgstore/blob_s3_test.go`
runs attachment conformance, migration, GC and erase through the real client.
Alternatives rejected: versitygw, Garage and SeaweedFS (not verified against
the versioning and encryption checks in `s3blob.New`; MinIO is the server the
client was tested with), and the unmaintained bitnami legacy image.

**Files to modify:** .github/actions/minio/action.yml, .github/workflows/ci.yml,
.testcoverage.yml, .go-arch-lint.yml, internal/s3blob/s3blob_test.go,
internal/s3blob/s3blobtest/s3blobtest.go, internal/store/pgstore/blob_s3_test.go.

## Security Considerations

- [x] Input sources identified (user input, config, external APIs)
- [x] ~~Input validation approach defined (allowlist preferred over blocklist)~~ (N/A: no new input in production code)
- [x] Security-sensitive operations identified (file access, auth, crypto)
- [x] Error handling doesn't leak sensitive information

**Input Sources & Validation:** Test environment variables only.

**Security-Sensitive Operations:** Building third-party code in CI: pinned
release tag, module checksums verified by Go. The server listens on loopback
with fixed test credentials and holds no real data, like the trust-auth
PostgreSQL service.

## Test Plan

- [x] Test scenarios documented for each acceptance criterion
- [x] Edge cases identified and documented
- [x] Negative test cases defined (invalid input, error conditions)
- [x] Integration test approach defined (not just unit tests)

**Test Scenarios:** Run locally against MinIO RELEASE.2025-10-15T17-29-55Z:
s3blob suite, `TestS3ConformanceAttachments`, `TestS3MigrationAndGarbageCollection`.

**Edge Cases:** Shared bucket across conformance subtests (each has its own
schema and so its own scope), cache miss builds MinIO.

**Negative Tests:** `RELA_TEST_S3_REQUIRED=1` without an endpoint fails.

## Risk Assessment

- [x] Technical risks assessed with mitigations
- [x] Security risks assessed (see Security Considerations)
- [x] Effort estimated (xs/s/m/l/xl)

**Risks:** A cold MinIO build adds about 3 minutes; mitigated by the cache.
The pinned release gets no upstream fixes; acceptable for a loopback test server.
Effort: s.

## Documentation Planning

For enhancements: identify what documentation needs updating.

- [x] ~~User-facing docs identified (skip if internal refactor)~~ (N/A: CI only)
- [x] ~~Docs-checklist will be created when entering implementation~~ (N/A: chore)

**Documentation Impact:** N/A - internal change; the test kit's package doc explains how to run the tests.

## Design Review

- [x] Run `/design-review` before starting implementation
- [x] All critical/significant findings addressed in plan

**Design Review Findings:** No critical or significant findings: no production
code changes. Minor: the server must be loopback-only (done).
