---
id: PLAN-9VJK6F4
type: planning-checklist
title: 'Planning: Triage the semgrep finding from the scheduled security scan (GH #275)'
started: "2026-12-14"
completed: "2026-12-14"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Understanding

- [x] Problem/requirements clearly understood
- [x] Scope defined (what's in/out documented below)
- [x] Acceptance criteria documented with specific test scenarios

**Scope:** In: the one result that the scheduled scan counts. Out: the 16
results that are already suppressed, and the gitleaks and osv-scanner findings.

**Acceptance Criteria:** see the ticket. The test for each is the workflow's
semgrep command, run locally with the workflow's version (1.181.0).

## Research

- [x] ~~For larger features: run `/research` to create a structured research doc~~ (N/A: one scanner finding)
- [x] ~~Searched for existing libraries that solve this problem~~ (N/A: one scanner finding)
- [x] Checked codebase for similar patterns or reusable code
- [x] ~~Looked for reference implementations in other projects~~ (N/A: the repository has its own suppression style)
- [x] Reviewed relevant rela concepts for prior art

**Existing Solutions:** TKT-D8WL4R triaged earlier findings with line-level
`nosemgrep` comments. `tools/scalerun/cmd/scalerun/run.go` suppresses the same
rule for a quoted schema name.

## Approach

- [x] Technical approach chosen and documented
- [x] Approach builds on existing patterns (not reinventing)
- [x] Alternatives considered (document why rejected)
- [x] Dependencies identified (packages, APIs, types)

**Technical Approach:** Add a `nosemgrep: pgx-sqli` comment with its reason
above the query.

Rejected: `SEMGREP_EXCLUDE_RULES`. The rule is useful elsewhere, so it stays
active.

**Files to modify:** `internal/tenant/erase_postgres.go`

## Security Considerations

- [x] Input sources identified (user input, config, external APIs)
- [x] Input validation approach defined (allowlist preferred over blocklist)
- [x] Security-sensitive operations identified (file access, auth, crypto)
- [x] ~~Error handling doesn't leak sensitive information~~ (N/A: no executable change)

**Input Sources & Validation:** The only variable in the SQL text is the schema
name. `Erase` is the only caller of `dropSchema`, which is the only caller of
`refuseUnerasedObjects`. `Erase` first runs `Tenant.validate`, which checks the
name against `schemaNamePattern` (`^[a-z][a-z0-9_]{0,30}$`).
`pgx.Identifier.Sanitize` then quotes the name and doubles any quote in it.

**Security-Sensitive Operations:** A read before a tenant schema is dropped. It
does not change.

## Test Plan

- [x] Test scenarios documented for each acceptance criterion
- [x] Edge cases identified and documented
- [x] ~~Negative test cases defined (invalid input, error conditions)~~ (N/A: no executable change)
- [x] ~~Integration test approach defined (not just unit tests)~~ (N/A: no executable change)

**Test Scenarios:** Run the workflow's semgrep command before and after. The
unsuppressed count, taken with the workflow's jq expression, goes from 1 to 0.
The total stays 17.

**Edge Cases:** `nosemgrep` works only on the reported line or the line before
it.

## Risk Assessment

- [x] Technical risks assessed with mitigations
- [x] Security risks assessed (see Security Considerations)
- [x] Effort estimated (xs/s/m/l/xl)

**Risks:** The comment could hide a later injection in the same statement. The
reason names what must stay true, so a reviewer can see when it stops holding.

## Documentation Planning

- [x] ~~User-facing docs identified (skip if internal refactor)~~ (N/A: internal change)
- [x] ~~Docs-checklist will be created when entering implementation~~ (N/A: chore)

## Design Review

- [x] ~~Run `/design-review` before starting implementation~~ (N/A: one comment line, no design choice)
- [x] ~~All critical/significant findings addressed in plan~~ (N/A: no design review run)
