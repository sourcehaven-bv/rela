---
id: PLAN-W2X48EI
type: planning-checklist
title: 'Planning: Group the fields of the widest API wire types'
started: "2026-12-24"
completed: "2026-12-24"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Understanding

- [x] Problem/requirements clearly understood
- [x] Scope defined (what's in/out documented below)
- [x] Acceptance criteria documented with specific test scenarios

**Scope:**

In: the field layout of `Entity`, `Config`, `ViewSection` and `Message` in
`pkg/apiwire/v1`. Out: any change to the JSON.

**Acceptance Criteria:**

1. No `//plimsoll` directive is left in `pkg/apiwire`, and `just plimsoll` passes.
2. The JSON keys, their order and `omitempty` stay the same.

## Research

- [x] ~~For larger features: run `/research` to create a structured research doc~~ (N/A: the approach is the one of TKT-N0IKN9)
- [x] ~~Searched for existing libraries that solve this problem~~ (N/A: no library needed)
- [x] Checked codebase for similar patterns or reusable code
- [x] ~~Looked for reference implementations in other projects~~ (N/A: internal refactor)
- [x] Reviewed relevant rela concepts for prior art

**Research Doc:**

N/A

**Existing Solutions:**

`Entity` already embedded `EntityLinks` and `EditState`.

## Approach

- [x] Technical approach chosen and documented
- [x] Approach builds on existing patterns (not reinventing)
- [x] Alternatives considered (document why rejected)
- [x] Dependencies identified (packages, APIs, types)

**Technical Approach:**

Move runs of adjacent fields into embedded structs named after their meaning.
encoding/json writes an embedded struct's fields in place, so the order does not
change. Alternative rejected: named fields, which would nest the JSON.

**Files to modify:**

`pkg/apiwire/v1/responses.go`, `pkg/apiwire/v1/channels.go`, and the composite
literals in `internal/httpapi`.

## Security Considerations

- [x] ~~Input sources identified (user input, config, external APIs)~~ (N/A: internal refactor, no behaviour change)
- [x] ~~Input validation approach defined (allowlist preferred over blocklist)~~ (N/A: internal refactor, no behaviour change)
- [x] ~~Security-sensitive operations identified (file access, auth, crypto)~~ (N/A: internal refactor, no behaviour change)
- [x] ~~Error handling doesn't leak sensitive information~~ (N/A: internal refactor, no behaviour change)

**Input Sources & Validation:**

N/A

**Security-Sensitive Operations:**

N/A

## Test Plan

- [x] Test scenarios documented for each acceptance criterion
- [x] Edge cases identified and documented
- [x] Negative test cases defined (invalid input, error conditions)
- [x] Integration test approach defined (not just unit tests)

**Test Scenarios:**

1. `just plimsoll`.
2. `TestGroupedWireKeys`, and a comparison of encoded output before and after.

**Edge Cases:**

Empty values, and values of the wrong type.

**Negative Tests:**

Decoding JSON with wrong types gives the same error text before and after.

## Risk Assessment

- [x] Technical risks assessed with mitigations
- [x] Security risks assessed (see Security Considerations)
- [x] Effort estimated (xs/s/m/l/xl)

**Risks:**

Unkeyed literals and code that reflects over direct fields break; keyed
literals still compile with Go 1.27.

## Documentation Planning

For enhancements: identify what documentation needs updating.

- [x] ~~User-facing docs identified (skip if internal refactor)~~ (N/A: internal refactor, no behaviour change)
- [x] ~~Docs-checklist will be created when entering implementation~~ (N/A: internal refactor, no behaviour change)

**Documentation Impact:**

None.

## Design Review

- [x] ~~Run `/design-review` before starting implementation~~ (N/A: fields move into embedded structs; no design choice beyond the grouping)
- [x] ~~All critical/significant findings addressed in plan~~ (N/A: no design review)

**Design Review Findings:**

N/A
