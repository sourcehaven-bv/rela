---
id: IMPL-8NUIHTU
type: implementation-checklist
title: 'Implementation: Client ceiling: relation_writes axis for relation-grant edges'
started: "2026-12-12"
completed: "2026-12-12"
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
- [x] No hardcoded values in assertions when object is in scope
- [x] Only specifying values that matter for the test
- [x] Interpolated values constructed from objects, not hardcoded
- [x] Property comparisons use original object, not hardcoded strings

## Manual Verification

- [x] Feature manually tested end-to-end
- [x] Each acceptance criterion verified with test scenario from planning
- [x] Edge cases manually verified

**Verification Evidence:** Scratch project (.ignored/manual-relwrites): person,
task, responsible_for, reports_to; planner role with assign-work; baseline
`agents` with create/update/delete [task]. `rela acl map --principal alice --as
agent --expect expect.yaml`:
- with `relation_writes: [responsible_for]`: "responsible_for: create from
person; delete from person; update from person", no write on person;
expectations match.
- without the key: "relation writes: none".
Automated: internal/acl/ceilingrelationwrites_test.go (AC1-8, load errors),
internal/entitymanager/ceiling_relationwrites_test.go (create, update, delete
through the manager; unlisted edge and person create denied), internal/aclaudit
A12 table test. Mutation check: disabling permitsRelationWrite fails 7 cases.

## Quality

- [x] Code follows project patterns (check similar code)
- [x] Checked for DRY opportunities — repeated literals, expressions, or
patterns extracted to a helper / constant / type where it sharpens the contract
(don't extract for its own sake; AGENTS.md "three similar lines is better than a
premature abstraction" still holds)
- [x] No security issues introduced
- [x] No silent failures (errors logged AND returned)
- [x] No debug code left behind
