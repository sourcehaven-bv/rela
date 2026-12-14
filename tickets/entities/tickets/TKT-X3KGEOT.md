---
id: TKT-X3KGEOT
type: ticket
title: 'Triage the semgrep finding from the scheduled security scan (GH #275)'
kind: chore
priority: medium
effort: xs
started: "2026-12-14"
completed: "2026-12-14"
status: done
---

## Description

GitHub issue #275: the scheduled security scan counts one semgrep finding
(`p/default`, severity ERROR). Judge it, then fix it or mark it as a false
positive with `nosemgrep` and a reason.

The scan's SARIF file holds 17 results. Semgrep marks 16 of them as suppressed
by an inline `nosemgrep` comment, and the workflow does not count those. Code
scanning still lists all 17 as open alerts.

## Finding

`pgx-sqli` in `refuseUnerasedObjects` (`internal/tenant/erase_postgres.go`):
false positive. The query joins only constants and one identifier, and
`pgx.Identifier.Sanitize` quotes that identifier. PostgreSQL takes no bind
parameter for a table name. `Erase`, the only path here, also checks the schema
name against `schemaNamePattern` first.

## Acceptance criteria

1. The finding carries a line-level `nosemgrep: pgx-sqli` comment with its reason.
2. The workflow's semgrep command, run locally, gives zero unsuppressed results.
3. No rule is disabled and no directory is excluded.
