---
id: PLAN-A7Z1BDK
type: planning-checklist
title: 'Planning: Hour-tracking example project built on rows'
started: "2026-11-30"
completed: "2026-11-30"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Understanding

- [x] Problem/requirements clearly understood
- [x] Scope defined (what's in/out documented below)
- [x] Acceptance criteria documented with specific test scenarios

**Scope:** In: `examples/hours` (schema, data-entry config, seed data, README).
Out: code changes; demos are not documented in docs-project.

**Acceptance Criteria:**
1. `rela validate` and `analyze all` pass on the example.
2. The data-entry app lists timesheets with roll-up totals and edits `entries` as a table.

## Research

- [x] ~~For larger features: run `/research`~~ (N/A: small example)
- [x] ~~Searched for existing libraries~~ (N/A: configuration only)
- [x] Checked codebase for similar patterns or reusable code
- [x] ~~Looked for reference implementations in other projects~~ (N/A: configuration only)
- [x] Reviewed relevant rela concepts for prior art

**Research Doc:** N/A

**Existing Solutions:** Follows `examples/todo-app` layout; rows syntax from
GUIDE-schema "Rows".

## Approach

- [x] Technical approach chosen and documented
- [x] Approach builds on existing patterns (not reinventing)
- [x] Alternatives considered (document why rejected)
- [x] Dependencies identified (packages, APIs, types)

**Technical Approach:** `project` and `timesheet` types; `entries` rows (date,
activity enum, hours decimal, note); `total_hours` and `entry_count` roll-ups. A
per-row project cell was rejected because rows cannot hold references yet; a
timesheet relates to one project instead.

**Files to modify:** `examples/hours/**`

## Security Considerations

- [x] ~~Input sources identified~~ (N/A: example configuration, no code)
- [x] ~~Input validation approach defined~~ (N/A: no code)
- [x] ~~Security-sensitive operations identified~~ (N/A: no code)
- [x] ~~Error handling doesn't leak sensitive information~~ (N/A: no code)

## Test Plan

- [x] Test scenarios documented for each acceptance criterion
- [x] ~~Edge cases identified and documented~~ (N/A: example data)
- [x] ~~Negative test cases defined~~ (N/A: covered by rows tests in TKT-0VGEGH3)
- [x] Integration test approach defined (not just unit tests)

**Test Scenarios:** Run validate/analyze; run rela-server on the example and add
a row in the browser.

## Risk Assessment

- [x] Technical risks assessed with mitigations
- [x] ~~Security risks assessed~~ (N/A: no code)
- [x] Effort estimated (xs/s/m/l/xl)

**Risks:** None beyond the example drifting from the schema; `rela validate`
catches that.

## Documentation Planning

- [x] User-facing docs identified (skip if internal refactor)
- [x] ~~Docs-checklist will be created when entering implementation~~ (N/A: chore, README only)

## Design Review

- [x] ~~Run `/design-review` before starting implementation~~ (N/A: configuration-only example)
- [x] ~~All critical/significant findings addressed in plan~~ (N/A: no design review)
