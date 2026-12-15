---
id: TKT-IVSYZU2
type: ticket
title: Run s3blob integration tests against MinIO in CI
kind: chore
priority: high
effort: s
started: "2026-12-07"
completed: "2026-12-07"
status: done
---

## Description

The `internal/s3blob` tests skip unless `RELA_TEST_S3_ENDPOINT` is set, so CI
never runs the real S3 client added in TKT-Q8DPNUC, and `.testcoverage.yml`
excludes the package. Start a MinIO server in the Test job and in the
pgstore-rest part of the Postgres Backend job, run the tests there with skips
treated as failures, and replace the coverage exclusion with a floor.
