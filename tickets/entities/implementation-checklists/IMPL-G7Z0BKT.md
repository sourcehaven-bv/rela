---
id: IMPL-G7Z0BKT
type: implementation-checklist
title: 'Implementation: Lua rela.detach_file: remove a file from a file property'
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

- [x] Feature manually tested end-to-end (via tests: the httpapi tests run real action scripts through POST /_actions against a real store and ACL)
- [x] Each acceptance criterion verified with test scenario from planning
- [x] Edge cases manually verified

**Verification Evidence:** `go test ./internal/lua/ ./internal/httpapi/
./internal/appbuild/` pass: TestDetachFile_* (binding shape, errors, absent
without backend, refused in a transaction, argument misuse),
TestDetachFile_ActionRemovesTheFile (removal, update audit, idempotent second
call), TestDetachFile_Refusals, TestDetachFile_FieldGates,
TestDetachFile_DenialIsAudited, TestDetachFile_BypassDoesNotWiden,
TestDetachFile_OutsideRequestIsGated, TestDetachFile_OtherFaceKeepsSharedBytes,
TestDetachFileHolder, TestScheduledLuaWriteDeps_CarriesAttachmentBindings.

## Quality

- [x] Code follows project patterns (check similar code)
- [x] Checked for DRY opportunities — repeated literals, expressions, or
patterns extracted to a helper / constant / type where it sharpens the contract
(don't extract for its own sake; AGENTS.md "three similar lines is better than a
premature abstraction" still holds)
- [x] No security issues introduced
- [x] No silent failures (errors logged AND returned)
- [x] No debug code left behind
