---
id: PLAN-ZT0GEXZ
type: planning-checklist
title: 'Planning: Reconcile drops renamed query indexes before it builds the new ones'
started: "2026-12-20"
completed: "2026-12-20"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Understanding

- [x] Problem/requirements clearly understood
- [x] Scope defined (what's in/out documented below)
- [x] Acceptance criteria documented with specific test scenarios

**Scope:** In: every pgstore derived-index family (unique, query, empty, list,
external-ref) creates missing indexes before it drops orphans. Out: `CREATE
INDEX CONCURRENTLY` (reconcile runs on one pooled connection under the open
path; a concurrent build needs a separate, non-transactional flow and its own
failure handling) and the rolling-deploy case where an old process drops a newer
layout's indexes (needs a layout-versioned prefix). Both stay open as residual
risks on this ticket's resolution.

**Acceptance Criteria:**
1. Renaming a query index (new property set) reports Created before Dropped, and the old index is gone afterwards.
2. Existing lifecycle tests (dry-run drop, operator-owned index untouched, cross-schema isolation) still pass.

## Research

- [x] ~~For larger features: run `/research`~~ (N/A: small reorder)
- [x] ~~Searched for existing libraries~~ (N/A: internal DDL ordering)
- [x] Checked codebase for similar patterns or reusable code
- [x] ~~Looked for reference implementations in other projects~~ (N/A: internal DDL ordering)
- [x] Reviewed relevant rela concepts for prior art

**Research Doc:** N/A

**Existing Solutions:** The five families repeated the same drop loop; it moves
into one helper, `dropOrphanIndexes`.

## Approach

- [x] Technical approach chosen and documented
- [x] Approach builds on existing patterns (not reinventing)
- [x] Alternatives considered (document why rejected)
- [x] Dependencies identified (packages, APIs, types)

**Technical Approach:** Extract `dropOrphanIndexes` and call it after each
family's create loop. Drops are visited in sorted order for stable output.

**Files to modify:** internal/store/pgstore/derivedschema.go, derivedxref.go,
derivedschema_db_test.go.

## Security Considerations

- [x] Input sources identified (user input, config, external APIs)
- [x] Input validation approach defined (allowlist preferred over blocklist)
- [x] Security-sensitive operations identified (file access, auth, crypto)
- [x] Error handling doesn't leak sensitive information

**Input Sources & Validation:** Index names come from schema config and pass
`safeDDLName`, unchanged.

**Security-Sensitive Operations:** DDL on the tenant schema; scope unchanged
(current_schema, owned prefix).

## Test Plan

- [x] Test scenarios documented for each acceptance criterion
- [x] Edge cases identified and documented
- [x] Negative test cases defined (invalid input, error conditions)
- [x] Integration test approach defined (not just unit tests)

**Test Scenarios:** `TestDerivedQueryIndex_RenameCreatesBeforeDrop` against
PostgreSQL; existing derivedschema db tests.

**Edge Cases:** dry run (no DDL, same outcomes); create failure (index
unenforced, old one still dropped as before).

**Negative Tests:** existing unsafe-name and duplicate-blocker tests.

## Risk Assessment

- [x] Technical risks assessed with mitigations
- [x] Security risks assessed (see Security Considerations)
- [x] Effort estimated (xs/s/m/l/xl)

**Risks:** During reconcile both indexes exist briefly (extra disk, extra write
cost); acceptable. Effort: s.

## Documentation Planning

- [x] ~~User-facing docs identified~~ (N/A: internal ordering)
- [x] ~~Docs-checklist will be created when entering implementation~~ (N/A: chore)

**Documentation Impact:** N/A - Internal change, no user-facing docs needed

## Design Review

- [x] ~~Run `/design-review` before starting implementation~~ (N/A: reorder of existing DDL steps, no new design)
- [x] ~~All critical/significant findings addressed in plan~~ (N/A: no design review run)

**Design Review Findings:** none
