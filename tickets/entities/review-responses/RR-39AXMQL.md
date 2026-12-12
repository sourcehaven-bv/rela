---
id: RR-39AXMQL
type: review-response
title: Entity filter unindexed; RenameEntity without now
finding: List by entity scans; rename cannot prune or judge expiry.
severity: minor
resolution: Indexes on target id and relation endpoints; RenameEntity takes now and marks a create op on the new id stale.
status: addressed
---
