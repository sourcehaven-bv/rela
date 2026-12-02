---
id: PLAN-N48IMDR
type: planning-checklist
title: 'Planning: Rows: stable row keys and row-level patch operations'
started: "2026-11-30"
completed: "2026-11-30"
status: done
---

## Understanding

- [x] Problem/requirements clearly understood
- [x] Scope defined (what's in/out documented below)
- [x] Acceptance criteria documented with specific test scenarios

**Scope:** In: row keys (validation, assignment on write), `entity.Patch.Rows`
ops (insert/update/remove, before), manager wiring, data-entry PATCH `rows`,
OpenAPI, schema guide. Out: Lua/MCP/CLI exposure, sync merge by key, the form
sending ops instead of the whole list.

**Acceptance Criteria:**
1. A changed rows value gets a key on every row; an unchanged one is untouched (TestRowKeys_AssignedOnChangeOnly).
2. insert/update/remove/before apply against the stored value (TestRowOps).
3. Concurrent patches of different rows all land (TestRowOps_ConcurrentDifferentRows, -race).
4. Bad keys and bad ops are refused (TestRowsValue, TestRowOps subtests, TestRowsPatchOps).

## Research

- [x] ~~For larger features: run `/research`~~ (N/A: RES-M4RSM7A already covers rows)
- [x] Searched for existing libraries that solve this problem (JSON Patch RFC 6902 is index-based, which is what keys replace)
- [x] Checked codebase for similar patterns or reusable code (entity.Patch, patchWithRetry CAS)
- [x] Looked for reference implementations in other projects (keyed list ops as in Automerge/CRDT lists, simplified)
- [x] Reviewed relevant rela concepts for prior art

**Research Doc:** RES-M4RSM7A

**Existing Solutions:** PatchEntity's compare-and-swap retry re-reads and
re-applies, which gives row-level merging for free.

## Approach

- [x] Technical approach chosen and documented
- [x] Approach builds on existing patterns (not reinventing)
- [x] Alternatives considered (document why rejected)
- [x] Dependencies identified (packages, APIs, types)

**Technical Approach:** See the ticket body (Design). Ops resolve to a
Properties upsert inside patchEntityOnce. Rejected: index-based JSON Patch
(indices shift under concurrent edits); a separate row store (rows are small by
design).

**Files to modify:** internal/metamodel/rows.go, internal/entity/writeapi.go,
internal/entitymanager/{rowops.go,manager.go,core.go},
internal/dataentry/write_handler.go, internal/openapi/schemas.go, docs-project
GUIDE-schema.

## Security Considerations

- [x] Input sources identified (user input, config, external APIs)
- [x] Input validation approach defined (allowlist preferred over blocklist)
- [x] Security-sensitive operations identified (file access, auth, crypto)
- [x] Error handling doesn't leak sensitive information

**Input Sources & Validation:** HTTP PATCH body; keys allowlisted
`[A-Za-z0-9_-]{1,64}`; op kinds allowlisted; op count capped.

**Security-Sensitive Operations:** Field-write gate and recheck see the op as a
property write; row ops resolve after the read gate and row ACL. See ticket
threat model.

## Test Plan

- [x] Test scenarios documented for each acceptance criterion
- [x] Edge cases identified and documented
- [x] Negative test cases defined (invalid input, error conditions)
- [x] Integration test approach defined (not just unit tests)

**Test Scenarios:** See acceptance criteria.

**Edge Cases:** keyless legacy rows, empty value, insert at end vs before, nil
cell clears, max exceeded via ops, concurrent writers.

**Negative Tests:** missing key, taken key, bad key, `key` in values, unknown
op, non-rows property, property also set/unset, field gate denial.

## Risk Assessment

- [x] Technical risks assessed with mitigations
- [x] Security risks assessed (see Security Considerations)
- [x] Effort estimated (xs/s/m/l/xl)

**Risks:** Keys appear in stored data of existing rows on next edit (accepted,
documented). Random key collision 2^-50 (validation refuses a duplicate).

## Documentation Planning

- [x] User-facing docs identified (skip if internal refactor)
- [x] Docs-checklist will be created when entering implementation

**Documentation Impact:** GUIDE-schema (rows section).

## Design Review

- [x] Run `/design-review` before starting implementation
- [x] All critical/significant findings addressed in plan

**Design Review Findings:** RR-8YK7LN8, RR-0Y22JBB
