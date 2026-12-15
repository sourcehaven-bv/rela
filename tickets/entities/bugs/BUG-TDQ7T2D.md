---
id: BUG-TDQ7T2D
type: bug
title: CI skips most postgres-tagged tests outside the store
description: The postgres job selected tests by hand. Twelve tests failed on the postgres build and many others never ran there, and CI did not report it.
priority: medium
effort: m
why1: Twelve tests open a project on the postgres build without a database URL, and the postgres job does not run them.
why2: The job picks packages and test names by hand. The new tests of leases, records, import and the server wiring were never added to the list.
why3: internal/cli and internal/httpapi were selected by name because some of their tests need the command sandbox, which does not start on ubuntu-24.04. A new test in them is left out without a sign.
why4: The test and sqlite jobs run on ubuntu-26.04, where the sandbox works. The postgres job stayed on 24.04 and kept the selection.
why5: Nothing compared the list in ci.yml with the packages that the postgres tag changes. A comment asked authors to keep it complete.
prevention: The job runs the packages whole, in a part on ubuntu-26.04. TestPostgresTestsRunInCI fails when the job leaves out a test that needs the postgres build or a database.
started: "2026-12-14"
completed: "2026-12-14"
status: done
---

## Description

The postgres job in `ci.yml` picks tests by package and by test name. Some tests
that behave differently under the `postgres` build tag are in neither list.
Twelve of them fail on develop, and CI did not report it.

`internal/cli`, all with "postgres build requires a database URL":

- `TestImportMapped_CLI`, `TestImportMapped_ControlCharacters`
- `TestLeaseCLI_TwoProcesses`, `TestLeaseCLI_VisibleToAnotherInstance`,
`TestLeaseCLI_Loop`, `TestLeaseCLI_Errors`
- `TestRecordsCLI`, `TestRecordsCLI_Refusals`, `TestRecordsCLI_NoRecordTypes`

`internal/dataentrywire`, with the same error:

- `TestServices_ListConditionApplies`, `TestServices_ReconcileServed`,
`TestServices_RequestScriptsSeeWithheldHostConfig`

Other tests pass, but no CI job runs them on postgres. Most of
`internal/cli/tenant_postgres_test.go` is an example: it only compiles with the
`postgres` tag, so it runs nowhere.

Five database suites have no build tag. They skip without a database, so they
never ran in CI either: `pgaudit`, `pglease`, `pgpiles`, `pgrecords` and
`pgmigstate`. `pgproposals` already ran, in the "others" part of the postgres
job, and failed on a skip.

`pkg/reladocs` also fails on the postgres build. `pkg/localbackend` does too,
but only the desktop app uses it, and that is never built for postgres.

## Reproduction

```bash
RELA_TEST_DATABASE_URL=postgres://... RELA_TEST_DATABASE_REQUIRED=1 \
  go test -tags postgres ./internal/cli/ ./internal/dataentrywire/
```
