---
id: PLAN-ODR3D4J
type: planning-checklist
title: 'Planning: named queries over several entity types'
started: "2026-12-14"
completed: "2026-12-14"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Understanding

- [x] Problem/requirements clearly understood
- [x] Scope defined (what's in/out documented below)
- [x] Acceptance criteria documented with specific test scenarios

**Scope:** see "Description" and "Design" in TKT-6N63RJ1. Out of scope: groups
over several types, live updates of the new route, params over a relation or a
date range, marks per row, and trees.

**Acceptance Criteria:** see "Acceptance" in the ticket. The threat table names
the test of each security requirement.

## Research

- [x] ~~For larger features: run `/research` to create a structured research doc~~ (N/A: the design reuses code that is in the repository)
- [x] ~~Searched for existing libraries that solve this problem~~ (N/A: specific to rela's queries)
- [x] Checked codebase for similar patterns or reusable code
- [x] ~~Looked for reference implementations in other projects~~ (N/A: specific to rela's queries)
- [x] Reviewed relevant rela concepts for prior art

**Existing Solutions:** lists with several `entity_types` (TKT-R639IM3), the read
of several types (TKT-65XPRD8) and named queries (TKT-DWE6MJO).

## Approach

- [x] Technical approach chosen and documented
- [x] Approach builds on existing patterns (not reinventing)
- [x] Alternatives considered (document why rejected)
- [x] Dependencies identified (packages, APIs, types)

**Technical Approach:** see "Design" in the ticket.

Rejected: one store query over all types. Each type has its own ACL, hidden
fields and condition, so one query could apply the rule of one type to another.

**Files to modify:** `internal/dataentryconfig`, `internal/conditionlint`,
`internal/schema`, `internal/httpapi`, `pkg/apiwire/v1` and the data entry guide.

## Security Considerations

- [x] Input sources identified (user input, config, external APIs)
- [x] Input validation approach defined (allowlist preferred over blocklist)
- [x] Security-sensitive operations identified (file access, auth, crypto)
- [x] Error handling doesn't leak sensitive information

See "Security requirements" and "Threat model" in the ticket.

## Test Plan

- [x] Test scenarios documented for each acceptance criterion
- [x] Edge cases identified and documented
- [x] Negative test cases defined (invalid input, error conditions)
- [x] Integration test approach defined (not just unit tests)

**Edge Cases:** a type the reader may not read, rows granted one by one, a
property hidden on one type, a hidden context, hidden linked rows, a condition
that compiles for one type only, a world, an instant, and each limit.

## Risk Assessment

- [x] Technical risks assessed with mitigations
- [x] Security risks assessed (see Security Considerations)
- [x] Effort estimated (xs/s/m/l/xl)

**Risks:** see "Remaining risks" in the ticket.

## Documentation Planning

- [x] User-facing docs identified
- [x] Docs-checklist will be created when entering implementation

## Design Review

- [x] Run `/design-review` before starting implementation
- [x] All critical/significant findings addressed in plan

The result is in "Design review" in the ticket.
