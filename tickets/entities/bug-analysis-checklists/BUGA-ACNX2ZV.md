---
id: BUGA-ACNX2ZV
type: bug-analysis-checklist
title: 'Analysis: IdP webhook principal is outside the reserved prefix'
started: "2026-12-20"
completed: "2026-12-20"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Reproduction

- [x] Bug reproduced locally
- [x] Minimal reproduction steps documented
- [x] Environment/conditions noted

Before the fix `principal.IsReserved("webhook:user.created")` is false
(principal_test "different namespace" row), and the stamping middleware lets a
`--principal-header` value of that name through
(`TestStampAuditPrincipal_OrdinaryUsersUnaffected`). With an acl.yaml assignment
`webhook:user.created: syncer`, that request holds `syncer`. Any deployment with
header or JWT identity.

## Root Cause

- [x] Immediate cause identified (why1)
- [x] Contributing factors found (why2-3)
- [x] Systemic cause explored (why4-5)

## Fix Planning

- [x] Fix approach determined
- [x] Regression test planned
- [x] Related areas checked for similar issues

Fix: `IDPWebhookPrefix` becomes `system:idp-webhook:`; acl.yaml load moves a
legacy `webhook:<event>` assignment to it with a warning (conflict is an error).
Tests: TestWebhook_RunsAsReservedPrincipal, the reserved header row,
TestValidate_MovesLegacyIDPWebhookAssignment, TestStampedNamesAreReserved.
Related: every other stamped name was checked and is reserved.
