---
id: RR-YC3N477
type: review-response
title: Approval could land on an unscanned commit
finding: gh pr review approves the current head, which may be newer than the commit the scan checked.
severity: significant
resolution: Approve through the reviews API with commit_id set to the scanned head SHA, and cancel older runs per PR with a concurrency group.
status: addressed
---
