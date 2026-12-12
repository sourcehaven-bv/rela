---
id: RR-V8GDXEY
type: review-response
title: Missing tests for inverse union, current_user.id and reuse order
finding: No test pinned an inverse-name union, an id = current_user.id constraint over a union, or typed-after-untyped reuse.
severity: minor
resolution: Added TestExpandTraversal_InverseUnion, TestLowerCondition_UntypedUnionBindsCurrentUserIDPerType and TestAnswer_TypedSpecAfterUntypedReusesItsPart.
status: addressed
---
