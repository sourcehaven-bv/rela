---
id: IMPL-08VDNED
type: implementation-checklist
title: 'Implementation: Field restrictions on a face should also protect the body text'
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

Tests: `internal/affordances/contentwrite_test.go` (verdicts, union, `when:`,
create not judged, no identity, `_content` as property refused, load errors),
`internal/entitymanager/content_fieldgate_test.go` (gated handle, grant write,
unchanged body, ungated handle),
`internal/httpapi/attachment_face_fields_test.go` `TestFaceFieldsBlock_Body`
(PATCH + `_fields` on a faced type),
`internal/httpapi/comments_suggestion_test.go`
`TestCommentSuggestion_AcceptRespectsBodyField`. Existing verdict tests and wire
goldens updated for the new `_content` entry. Both HTTP tests fail with the
check disabled.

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

**Verification Evidence:** rela-server built from this branch on a scratch
project: `document` with faces concept/vastgesteld, role `ciso` with `update:
[document@vastgesteld]` and `fields: document@vastgesteld: [signed_pdf]`, role
`admin` unrestricted, identity via `--principal-header`.
1. GET DOC-001@vastgesteld as carol (ciso): `_fields` = `{"_content":{"writable":false},"title":{"writable":false}}` (AC6).
2. PATCH `{"content":"Herschreven tekst."}` as carol: 403 `field-affordance:read-only:_content`; denied-write audit row recorded (AC1).
3. PATCH `{"properties":{"signed_pdf":"getekend.pdf"},"content":"<unchanged>"}` as carol: 200; stored body unchanged, signed_pdf set (AC2).
4. PATCH title as carol: 403 `field-affordance:read-only:title` (unchanged behaviour).
5. PATCH body as alice (no block): 200 (AC4).
AC3, AC5, AC7 are covered by the automated tests listed above.

## Quality

- [x] Code follows project patterns (check similar code)
- [x] Checked for DRY opportunities — repeated literals, expressions, or
patterns extracted to a helper / constant / type where it sharpens the contract
(don't extract for its own sake; AGENTS.md "three similar lines is better than a
premature abstraction" still holds)
- [x] No security issues introduced
- [x] No silent failures (errors logged AND returned)
- [x] No debug code left behind
