---
id: BUG-A6X557U
type: bug
title: Tenant scheduler test fails and CI does not run it
description: TestTenantScheduler_WritesOnlyIntoItsTenant guards that a tenant's audit records stay in that tenant. It fails on develop, and CI never runs it.
priority: high
effort: s
why1: The test looks for one directory of JSONL audit files per tenant. The postgres build no longer writes those files.
why2: TKT-USQBMG6 moved the audit log into a table in the tenant's schema. It updated the tests in internal/tenant but not this one in internal/cli.
why3: CI did not report the failure. The postgres job selects the internal/cli tests by name, and the tenant tests are not in the selection.
why4: Some internal/cli tests need a command sandbox that the runner of the postgres job does not have, so that job cannot run the whole package.
why5: Nothing checks that a postgres-tagged test runs in CI. A comment in ci.yml asks authors to keep the list complete.
prevention: The postgres job now runs this test. The test reads the audit log of both tenants from the database.
started: "2026-12-14"
completed: "2026-12-14"
status: done
---

## Description

`TestTenantScheduler_WritesOnlyIntoItsTenant` in
`internal/cli/tenant_postgres_test.go` looks for one directory of JSONL audit
files per tenant. Since TKT-USQBMG6 the postgres build keeps the audit log in a
table in the tenant's schema. The test finds no files and fails. Tenant
separation itself works.

The postgres job in CI selects the tests of `internal/cli` by name. The tenant
tests are not in that selection, so nothing reported the failure.

## Reproduction

```bash
RELA_TEST_DATABASE_URL=... go test -tags postgres \
  -run TestTenantScheduler_WritesOnlyIntoItsTenant ./internal/cli/
```

## Expected

The test reads both tenants' audit logs from the database, and CI runs it.
