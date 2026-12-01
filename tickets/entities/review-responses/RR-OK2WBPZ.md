---
id: RR-OK2WBPZ
type: review-response
title: Delete permission not probed
finding: Removing a ref deleted an edge without checking unlink permission first
severity: significant
resolution: probeRowRefEdge runs for OpDelete; TestRowRefs_RemovalNeedsDeletePermission
status: addressed
---
