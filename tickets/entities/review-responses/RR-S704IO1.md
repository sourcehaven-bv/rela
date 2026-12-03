---
id: RR-S704IO1
type: review-response
title: Pre-move GET cannot be aborted
finding: moveRelationCard passes no AbortSignal.
severity: nit
reason: Matches the property path, whose update also takes no signal; an unmount during a drag is rare and the write is still guarded by the token.
status: wont-fix
---
