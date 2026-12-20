---
id: RR-OMGBCO2
type: review-response
title: Some refusals arguably deserve 403 or 409 rather than 422
finding: isWriteRefusal answers CreateErrForbidden, ErrConcurrentChange and ErrTriggerDepthExceeded as 422; 403, 409 or 500 would be more precise.
severity: nit
reason: The 422 for these predates this change and clients already handle it; changing status codes is a wire contract change outside a disclosure fix and needs its own ticket and a frontend check.
status: wont-fix
---
