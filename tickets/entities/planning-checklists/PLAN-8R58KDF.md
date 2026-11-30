---
id: PLAN-8R58KDF
type: planning-checklist
title: 'Planning: Rename internal/dataentry to internal/httpapi'
started: "2026-11-30"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Understanding

- [x] Problem/requirements clearly understood
- [x] Scope defined (what's in/out documented below)
- [x] Acceptance criteria documented with specific test scenarios

**Scope:** Move `internal/dataentry` to `internal/httpapi` and rename the
package. Update imports, arch-lint, archguard, rule globs, coverage,
commentlint, lint config, justfile, scripts, CI, frontend and docs-project
path references. Out of scope: URLs, wire format, behaviour,
`dataentryconfig`, `dataentrywire`, the product name and historical tickets.

**Acceptance Criteria:**
1. Build, vet, arch-lint, lint, agentrules, comment gates and tests pass.
2. No stale `internal/dataentry` path outside history.

## Research

- [x] ~~For larger features: run `/research`~~ (N/A: mechanical rename)
- [x] ~~Searched for existing libraries~~ (N/A: mechanical rename)
- [x] Checked codebase for similar patterns or reusable code
- [x] ~~Looked for reference implementations~~ (N/A: mechanical rename)
- [x] ~~Reviewed relevant rela concepts~~ (N/A: mechanical rename)

**Research Doc:** N/A

**Existing Solutions:** N/A

## Approach

- [x] Technical approach chosen and documented
- [x] Approach builds on existing patterns (not reinventing)
- [x] ~~Alternatives considered~~ (N/A: the ticket fixes the approach)
- [x] Dependencies identified (packages, APIs, types)

**Technical Approach:** `git mv`, then a scripted replace of the import path,
package clause and `dataentry.` qualifiers; rename the arch-lint component.

**Files to modify:** Every file that names the path.

## Security Considerations

- [x] ~~Input sources identified~~ (N/A: no behaviour change)
- [x] ~~Input validation approach defined~~ (N/A: no behaviour change)
- [x] ~~Security-sensitive operations identified~~ (N/A: no behaviour change)
- [x] ~~Error handling doesn't leak sensitive information~~ (N/A: no behaviour change)

**Input Sources & Validation:** N/A

**Security-Sensitive Operations:** N/A

## Test Plan

- [x] Test scenarios documented for each acceptance criterion
- [x] ~~Edge cases identified~~ (N/A: existing suite covers behaviour)
- [x] ~~Negative test cases defined~~ (N/A: no new behaviour)
- [x] Integration test approach defined (not just unit tests)

**Test Scenarios:** The existing Go suite and CI e2e jobs run unchanged.

**Edge Cases:** N/A

**Negative Tests:** N/A

## Risk Assessment

- [x] Technical risks assessed with mitigations
- [x] ~~Security risks assessed~~ (N/A: no behaviour change)
- [x] Effort estimated (xs/s/m/l/xl)

**Risks:** A missed path glob silently unloads a rule or coverage floor;
agentrules and the final grep catch that.

## Documentation Planning

- [x] ~~User-facing docs identified~~ (N/A: internal refactor)
- [x] ~~Docs-checklist will be created~~ (N/A: chore)

**Documentation Impact:** N/A, internal change; path mentions updated.

## Design Review

- [x] ~~Run `/design-review` before starting implementation~~ (N/A: mechanical rename with no design change)
- [x] ~~All critical/significant findings addressed in plan~~ (N/A: no design review)

**Design Review Findings:** N/A
