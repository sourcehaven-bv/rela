---
id: RR-HCZQUG1
type: review-response
title: Kanban treats a 412 as a generic failure
finding: A 412 shows a move failure and rolls back without naming the conflict.
severity: minor
reason: The mutation's onError uses getErrorMessage, which maps precondition_failed to errors.preconditionFailed (This was changed elsewhere. Reload and try again.), and rolls back; the list refetch on settle brings fresh tokens.
status: wont-fix
---
