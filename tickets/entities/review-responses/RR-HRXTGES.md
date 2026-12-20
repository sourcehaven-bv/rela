---
id: RR-HRXTGES
type: review-response
title: Rename warning only in the log
finding: rela acl audit cannot report it.
severity: minor
reason: The log warning repeats on every load until the key is renamed and the old name is inert; an aclaudit finding would need policy state that outlives the move. Worth adding if operators miss the warning.
status: deferred
---
