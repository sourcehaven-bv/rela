---
id: PLAN-1VBEXKA
type: planning-checklist
title: 'Planning: Row properties in a graph query authorization branch'
started: "2026-12-13"
completed: "2026-12-13"
status: done
---

## Understanding

- [x] Problem/requirements clearly understood
- [x] Scope defined (what's in/out documented below)
- [x] Acceptance criteria documented with specific test scenarios

**Scope:** `store.GraphBranch` gains `Props`, rendered by pgstore, sqlitestore
and graphquerynaive. No ACL code uses it yet; that is TKT-3X3P163.

**Acceptance Criteria:**

1. A branch matches only rows whose properties meet every predicate, alone and
together with a relation and a face list.
2. Each face row is judged on its own values, before the world ranks.
3. Under a read instant the predicate reads today's row. A row deleted since
matches nothing, a negated predicate included. So does a row whose id another
entity took after a delete.
4. A malformed predicate answers `store.ErrInvalidQuery` on every backend.

## Research

- [x] ~~For larger features: run `/research` to create a structured research doc~~ (N/A: one field on an existing type)
- [x] Searched for existing libraries that solve this problem
- [x] Checked codebase for similar patterns or reusable code
- [x] Looked for reference implementations in other projects
- [x] Reviewed relevant rela concepts for prior art

**Existing Solutions:** `GraphBranch.FaceIn` already filters candidate rows
before the rank, and `propCondOn` already renders a predicate against a table
alias. `storeutil.LiveTable` already reads today's edges under an instant.

## Approach

- [x] Technical approach chosen and documented
- [x] Approach builds on existing patterns (not reinventing)
- [x] Alternatives considered (document why rejected)
- [x] Dependencies identified (packages, APIs, types)

**Technical Approach:** `buildAnySQL` adds one condition per predicate. The row
alias carries a marker that `storeutil.ResolveLive` turns into a read of the
live row only when an instant is bound. An ordinary read keeps the plain column,
so an index on it still serves.

**Alternatives rejected:** always joining the live table, which costs a lookup
per row on every ordinary read.

**Files to modify:** `internal/store/graphquery.go`, the three backends,
`storeutil/instant.go`, `storetest`.

## Security Considerations

- [x] Input sources identified (user input, config, external APIs)
- [x] Input validation approach defined (allowlist preferred over blocklist)
- [x] Security-sensitive operations identified (file access, auth, crypto)
- [x] Error handling doesn't leak sensitive information

The field is part of the read gate, so the asset is the content and existence
of rows a reader may not see. Threats and measures:

- A backend or the search path drops or misjudges the predicate and shows hidden
rows. The conformance suite and the randomized comparison pin every backend.
Postgres search runs the same builder and refuses a gate query whose conditions
it would not render.
- A read of the past shows a row that is closed now. The predicate reads today's
row.
- Another entity reuses the id after a delete and its values open the old row.
The versions written since the instant tell the two apart. This relies on the
delete version being recorded, as all history does. The stores never give a
renamed id to another entity, so a rename needs no check.
- Injection through a value or a property name. Values are bound parameters and
names go through the existing path builder.
- A malformed predicate answers `store.ErrInvalidQuery`, never a wider result.

## Test Plan

- [x] Test scenarios documented for each acceptance criterion
- [x] Edge cases identified and documented
- [x] Negative test cases defined (invalid input, error conditions)
- [x] Integration test approach defined (not just unit tests)

Cases in `storetest`: graph query, matching faces, read instant, search, and the
randomized comparison, run on fs, memory, sqlite and postgres. Edge cases:
absent, null, empty and list values.

## Risk Assessment

- [x] Technical risks assessed with mitigations
- [x] Security risks assessed (see Security Considerations)
- [x] Effort estimated (xs/s/m/l/xl)

Effort: m. Risk: a backend judges a value differently. Mitigation: the
randomized comparison emits branch predicates.

## Documentation Planning

- [x] ~~User-facing docs identified (skip if internal refactor)~~ (N/A: internal store API)
- [x] Docs-checklist will be created when entering implementation

## Design Review

- [x] Run `/design-review` before starting implementation
- [x] All critical/significant findings addressed in plan

**Design Review Findings:** reviewed together with the design of conditional
grants (TKT-3X3P163). The choice was to put the condition in an `Any` branch,
because top-level predicates narrow every role at once. The finding on this part
was that a historical read must judge today's row; criterion 3 covers it.
