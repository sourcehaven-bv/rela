---
id: IMPL-0RZZT43
type: implementation-checklist
title: 'Implementation: named queries over several entity types'
started: "2026-12-14"
completed: "2026-12-14"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Development

- [x] Unit tests written for new code
- [x] Integration tests written (test full flow, not just units)
- [x] Happy path implemented
- [x] Edge cases from planning handled
- [x] Error handling in place (errors surfaced, not swallowed)

## Test Quality

- [x] Using fixture builders or factories for test data
- [x] ~~No hardcoded values in assertions when object is in scope~~ (N/A: the cases name the fixture ids they expect)
- [x] Only specifying values that matter for the test
- [x] ~~Interpolated values constructed from objects, not hardcoded~~ (N/A: no interpolated values)
- [x] Property comparisons use original object, not hardcoded strings

## Manual Verification

- [x] Feature manually tested end-to-end
- [x] Each acceptance criterion verified with test scenario from planning
- [x] Edge cases manually verified

**Verification Evidence:** every test in the threat table passes on the memory
store. The ACL tests (`TestQueryRows_*` that take a store) also pass on SQLite and
on PostgreSQL. `TestQueryRows_AsOf` runs on SQLite only, because the memory store
has no history. `TestQueryRows_Limits` uses made-up rows for the limit of 20,000.

The tests fail, as they must, for each of these faults made on purpose: the hidden
sort is removed instead of replaced, the condition of another type is accepted, the
limit counts hidden linked rows, the store path ignores the context, and the limit
on rows is left out.

Checked by hand on a running `rela-server` with a copy of the golden fixture and
seven entities, as three users: the order and pages over two types, the hidden
default sort with `meta.sort_ignored`, `q`, and the answers 400 and 404.
Not checked by hand: `as_of`, `world`, `via` and the 422 limit. Tests cover these.

## Quality

- [x] Code follows project patterns (check similar code)
- [x] Checked for DRY opportunities
- [x] No security issues introduced
- [x] No silent failures (errors logged AND returned)
- [x] No debug code left behind
