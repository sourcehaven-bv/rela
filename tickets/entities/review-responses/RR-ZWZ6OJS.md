---
id: RR-ZWZ6OJS
type: review-response
title: IsUnionTraversal also true for refused shapes; ScopeUnionTraversal is a pass-through
finding: IsUnionTraversal reports a union with property constraints too; ScopeUnionTraversal only wraps it.
severity: minor
resolution: IsUnionTraversal's doc states that it detects a last-hop union without type=; that is what both refusals need. ScopeUnionTraversal is LowerScope's own check and stays with it.
reason: IsUnionTraversal's doc states that it detects a last-hop union without type=; that is what both refusals need. ScopeUnionTraversal is LowerScope's own check and stays with it.
status: wont-fix
---
