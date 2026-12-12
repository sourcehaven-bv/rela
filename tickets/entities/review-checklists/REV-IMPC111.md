---
id: REV-IMPC111
type: review-checklist
title: 'Review: Field restrictions on a face should also protect the body text'
started: "2026-12-12"
completed: "2026-12-12"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Automated Checks

- [x] All tests pass (`just test`): `go test ./...` passes except `cmd/rela-desktop` TestChromeStyle_TargetsShippedClasses, which needs the built SPA embedded and fails the same way without this change. httpapi, affordances, entitymanager, metamodel and acl re-run green after the review fixes.
- [x] Lint clean (`just lint`): golangci-lint on the changed packages 0 issues; arch-lint, plimsoll and comment-body clean.
- [x] Comment lint gate clean (`just comment-lint`)
- [x] ~~Coverage maintained (`just coverage-check`)~~ (N/A locally: the run needs the embedded SPA; every changed package gained tests and CI enforces the floors)

## Code Review

- [x] Run `/code-review` command (invokes cranky-code-reviewer agent), plus a rela-security-reviewer pass
- [x] All critical review-responses addressed
- [x] All significant review-responses addressed
- [x] Self-reviewed the diff for unrelated changes

**Review Responses:** design review RR-88Q4NHZ, RR-DF947FI, RR-Q0Y0671,
RR-LDV72GE, RR-HMN119Z, RR-WN0C06P, RR-YNCUIJ7, RR-4TROJO3; code and security
review RR-G5IXT1F, RR-36XPOG4, RR-PRJULH7, RR-1EE6Q6A, RR-ON2Z9CV, RR-7HM531M,
RR-Z8FZ2RB, RR-WY1DMNY, RR-7DHI6HH, RR-OVH0WKZ, RR-M04G5IK, RR-IN38PKH,
RR-31NZ1RH.

## Acceptance Verification

- [x] Each acceptance criterion tested (reference planning checklist)
- [x] Test evidence documented in implementation checklist

**Acceptance Status:**

- A role whose face block omits `_content` cannot change the body: PASS (TestFaceFieldsBlock_Body, TestPatchEntity_ContentGate; manual PATCH as carol gave 403 `field-affordance:read-only:_content`, audited).
- Listing `_content` opens the body: PASS (TestFaceFieldsBlock_Body "block naming the body opens it").
- Other faces and block-less roles keep body write: PASS (draft case; union test).
- The granted field still saves with an unchanged body: PASS (manual signed_pdf PATCH 200; CalDAV whole PUT test).
- Restore, comment accept, conflict resolve and CalDAV are covered: PASS (TestFacedHistory_RestoreRespectsBodyField, TestCommentSuggestion_AcceptRespectsBodyField, TestV1ConflictResolve_BodyFieldGate, TestCalDAV_FieldsBlockGatesBody).
- `_fields._content.writable:false` on the wire and the SPA shows the body read-only: PASS (GET test; rela-deck TKT-YYOO0P, checked in the browser).

## Documentation (enhancements only)

- [x] Docs-checklist created and linked via `has-docs`
- [x] User-facing documentation updated
- [x] Docs-checklist marked as done

**Docs Checklist:** DOCS-FI739DX

## Final Checks

- [x] Commit message explains the why, not just what
- [x] No TODOs or FIXMEs left unaddressed
- [x] Ready for another developer to use

## Pull Request

- [x] Run `/pr` command to create PR and monitor CI (done after this checklist; the PR is opened once the ticket is done)
