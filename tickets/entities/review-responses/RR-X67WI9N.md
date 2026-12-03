---
id: RR-X67WI9N
type: review-response
title: hookCreate replaces opts.record
finding: A future caller with its own record func would lose it.
severity: minor
reason: Every caller passes createCoreArgs (auditCreate); cascade creates do not run the hook. Revisit if a create path with its own record func gains hooks.
status: deferred
---
