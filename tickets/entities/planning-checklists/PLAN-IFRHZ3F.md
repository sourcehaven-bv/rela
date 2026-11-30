---
id: PLAN-IFRHZ3F
type: planning-checklist
title: 'Planning: Placeable Search and Analysis sidebar entries'
started: "2026-11-29"
completed: "2026-11-29"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Understanding

- [x] Problem/requirements clearly understood
- [x] Scope defined (what's in/out documented below)
- [x] Acceptance criteria documented with specific test scenarios

**Scope:** In scope: `analysis: true` nav entry, suppressing the pinned
Search/Analysis row when the navigation places it, validation of contradictory
`builtins:`, Configure editor support and docs. Out of scope: Inbox and the flow
rows, and changing the default for trees that place nothing.

**Acceptance Criteria:** See ticket AC 1-5. Each is covered by a test, as listed
under Test Plan.

## Research

- [x] ~~For larger features: run `/research`~~ (N/A: small change on an existing pattern)
- [x] ~~Searched for existing libraries~~ (N/A: config-only change)
- [x] Checked codebase for similar patterns or reusable code
- [x] ~~Looked for reference implementations in other projects~~ (N/A: extends rela's own `search: true` entry)
- [x] Reviewed relevant rela concepts for prior art

**Research Doc:** N/A

**Existing Solutions:** `search: true` / `settings: true` nav entries
(`navEntryToSidebarItem`), `builtins:` (TKT-JEAR2UA).

## Approach

- [x] Technical approach chosen and documented
- [x] Approach builds on existing patterns (not reinventing)
- [x] Alternatives considered (document why rejected)
- [x] Dependencies identified (packages, APIs, types)

**Technical Approach:** See the ticket's Design section. Rejected alternative:
switching the pinned rows off by default. That would change every existing
sidebar.

**Files to modify:** dataentryconfig (config.go, builtins.go, naventities.go,
space.go, icondefs), dataentry/views_handler.go, configedit/allowlist.go, the
frontend Configure navigation editor, GUIDE-data-entry.

## Security Considerations

- [x] Input sources identified (user input, config, external APIs)
- [x] Input validation approach defined (allowlist preferred over blocklist)
- [x] Security-sensitive operations identified (file access, auth, crypto)
- [x] Error handling doesn't leak sensitive information

**Input Sources & Validation:** The only input is operator config. It is a
boolean key, validated at load like the other target kinds.

**Security-Sensitive Operations:** None. The sidebar is a UX filter, and the
pages keep their own ACL (see the threat model in the ticket).

## Test Plan

- [x] Test scenarios documented for each acceptance criterion
- [x] Edge cases identified and documented
- [x] Negative test cases defined (invalid input, error conditions)
- [x] Integration test approach defined (not just unit tests)

**Test Scenarios:** TestPlacedBuiltins (AC2: top level, group, both, none).
TestSidebarBuiltins_PlacedInNavigation (AC1, AC2, AC3 through the HTTP handler
with spaces). TestValidatePlacedBuiltins (AC4).

**Edge Cases:** A placed entry with `permission:`. Placement in one space only.
A space home that is not a placement.

**Negative Tests:** A `builtins:` entry (hidden, hidden_on_phone or permission)
for a placed row fails to load.

## Risk Assessment

- [x] Technical risks assessed with mitigations
- [x] Security risks assessed (see Security Considerations)
- [x] Effort estimated (xs/s/m/l/xl)

**Risks:** An operator who places Search with a `permission:` hides it from
non-holders entirely. This is documented.

## Documentation Planning

- [x] User-facing docs identified (skip if internal refactor)
- [x] Docs-checklist will be created when entering implementation

**Documentation Impact:** docs/data-entry.md, generated from GUIDE-data-entry.

## Design Review

- [x] Run `/design-review` before starting implementation
- [x] All critical/significant findings addressed in plan

**Design Review Findings:** RR-3N2WG92, RR-GTOZRZ9, RR-YIJAVKY, RR-ZMFODES
