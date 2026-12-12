---
id: RR-E8BLBS2
type: review-response
title: Path can be swapped between check and bind
finding: bwrap follows a symlink created after the check.
severity: minor
reason: Only the operator or desktop user can write the project (agreed threat model)\; documented on ResolveReadPaths.
status: wont-fix
---
