---
id: RR-EFHOJIB
type: review-response
title: Per-entity permissions and role-name checks are not row-scoped
finding: HoldsPermissionForEntity (transitions, flows, version tags, comments, realtime, field writes) and flowsteps holds/mayHold use computeForEntity or role names without a row filter. The filter must live in computeForEntity and the prime, with a rule for face-less questions.
severity: significant
resolution: rolesApplyingTo filters the roles behind HoldsPermissionForEntity by the read condition on the stored row. Flow steps and flow update events use the same filter (acl.RolesForSubject), and comment counts use acl.RowsWithGlobalPermission. TestRowGrants_PermissionNeedsAReadableRow, TestFlowControl_ConditionalRole, TestCommentCounts_ConditionalRole.
status: addressed
---
