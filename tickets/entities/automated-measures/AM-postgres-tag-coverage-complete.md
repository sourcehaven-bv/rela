---
id: AM-postgres-tag-coverage-complete
type: automated-measure
title: The Postgres CI step covers every postgres-tagged package
kind: ci
location: .github/workflows/ci.yml (Postgres Backend → "Run composition-root wiring tests against PostgreSQL")
status: active
description: 'Extends AM-postgres-tagged-wiring-tests from appbuild+cli to every package holding a postgres-tagged file — adding internal/httpapi and internal/docscli, which CI compiled on every PR and never ran. The load-bearing addition is internal/httpapi: TestStoreEventBridgeCrossProcessSSE is the only end-to-end proof that a write in one process reaches another process''s SSE feed over LISTEN/NOTIFY (TKT-WZYWM9), on the payload path TKT-9TOEBH rewrote. Verified non-vacuous by mutation: with l.store.emit(fe.ev) removed from the pgstore listener, the step fails in 5.2s; unmutated it passes under -race. TestPostgresTestsRunInCI fails when the job leaves out a test that needs the postgres build or a database.'
---

## What it catches

A regression in cross-process change delivery — the LISTEN/NOTIFY path behind
live-reload in a multi-process postgres deployment. Before this, that path had
**no** CI coverage at any level: the only test exercising it is postgres-tagged,
and no job ran tagged tests outside `pgstore` and (since BUG-3KQW7P)
`appbuild`/`cli`.

## How it is enforced

`TestPostgresTestsRunInCI` in `internal/archguard` reads the `go test` commands
of the postgres job in `ci.yml`. It fails when that job does not select a test
of a package that

- has a build constraint on the `postgres` tag,
- links `internal/appbuild` into its tests, or
- reads `RELA_TEST_DATABASE_URL` in a test (BUG-TDQ7T2D).
