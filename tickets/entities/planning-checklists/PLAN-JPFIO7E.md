---
id: PLAN-JPFIO7E
type: planning-checklist
title: 'Planning: Relation param for named queries'
started: "2026-12-16"
completed: "2026-12-16"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Understanding

- [x] Problem/requirements clearly understood
- [x] Scope defined (what's in/out documented below)
- [x] Acceptance criteria documented with specific test scenarios

**Scope:** see "Description" and "Design" in TKT-TAPHLG3. Out of scope: a
range param, live updates of `/_queries/{id}/rows`, and two hops.

**Acceptance Criteria:** see "Acceptance" in the ticket. The threat table names
the test of each security requirement.

## Research

- [x] ~~For larger features: run `/research` to create a structured research doc~~ (N/A: small change that reuses the anchor code)
- [x] ~~Searched for existing libraries that solve this problem~~ (N/A: specific to rela's queries)
- [x] Checked codebase for similar patterns or reusable code
- [x] ~~Looked for reference implementations in other projects~~ (N/A: specific to rela's queries)
- [x] Reviewed relevant rela concepts for prior art

**Existing Solutions:** query anchors (`anchorReach`, `queryContext`) and the
id set of a read (`reach`, TKT-6N63RJ1).

## Approach

- [x] Technical approach chosen and documented
- [x] Approach builds on existing patterns (not reinventing)
- [x] Alternatives considered (document why rejected)
- [x] Dependencies identified (packages, APIs, types)

**Technical Approach:** see "Design" in the ticket.

Rejected: the relation filter of a list (`filter[<relation>]`), for the reasons
in the description. Rejected: carrying `p.<name>` through the expanded query to
the page scope, because a route that misses the key would not narrow.

**Files to modify:** `internal/dataentryconfig/queries.go`,
`internal/httpapi/namedquery.go`, `pagescope.go`, `query_rows.go`,
`entity_read_handler.go`, `listgrouped.go`, the data entry guide and the
package API snapshots.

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

**Edge Cases:** hidden, missing, malformed, wrong-type and unrelated ids; a
hidden face; ids that all miss; repeated and empty values; each limit at and
one above; the anchor and a tab scope together with the param; an instant.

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
