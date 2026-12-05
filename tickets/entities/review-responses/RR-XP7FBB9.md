---
id: RR-XP7FBB9
type: review-response
title: conferredBranches ignored conferredEdge ok
finding: With an empty member set the edge is nil; a later edit could emit an edge-free branch that grants faces on every row.
severity: minor
resolution: conferredBranches skips a relation with no edge so it fails closed on its own.
status: addressed
---
