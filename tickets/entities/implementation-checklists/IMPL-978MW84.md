---
id: IMPL-978MW84
type: implementation-checklist
title: 'Implementation: rela.get_version returns nil for versions written before a type rename'
started: "2026-12-07"
completed: "2026-12-07"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Development

- [x] Unit tests written for new code (visibility TestHistory_FormerTypeVersion; lua TestHistory_GetVersionAfterTypeRename, TestHistory_FormerTypeNeedsSchemaAndLifecycle)
- [x] Integration tests written (test full flow, not just units) (TestSQLiteLuaHistoryAfterTypeRename runs a real rename migration on sqlite)
- [x] Happy path implemented
- [x] Edge cases from planning handled (declared other type, other face, purge row, id reuse after delete, nil schema, undeclared properties)
- [x] Error handling in place (errors surfaced, not swallowed) (ErrVersionUnreadable raised as version_unreadable)

## Test Quality

- [x] Using fixture builders or factories for test data (snapshot/version helpers, renamedTypeStore)
- [x] No hardcoded values in assertions when object is in scope
- [x] Only specifying values that matter for the test
- [x] Interpolated values constructed from objects, not hardcoded (current schema hash computed from the metamodel)
- [x] Property comparisons use original object, not hardcoded strings

## Manual Verification

- [x] Feature manually tested end-to-end (sqlite end-to-end test drives a scheduled Lua runtime)
- [x] Each acceptance criterion verified with test scenario from planning
- [x] Edge cases manually verified (covered by the unit tests above)

**Verification Evidence:** go test for visibility, lua, metamodel, appbuild,
httpapi pass; go test -tags sqlite ./internal/appbuild -run TestSQLiteLua
passes; golangci-lint (sqlite, postgres tags), arch-lint, commentlint,
commentbody and plimsoll clean.

## Quality

- [x] Code follows project patterns (check similar code)
- [x] Checked for DRY opportunities — repeated literals, expressions, or
patterns extracted to a helper / constant / type where it sharpens the contract
(don't extract for its own sake; AGENTS.md "three similar lines is better than a
premature abstraction" still holds)
- [x] No security issues introduced (design review and security review)
- [x] No silent failures (errors logged AND returned)
- [x] No debug code left behind
