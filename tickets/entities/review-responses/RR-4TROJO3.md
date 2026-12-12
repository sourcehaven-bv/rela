---
id: RR-4TROJO3
type: review-response
title: 'Design: UpdateEntity on a field-gated handle runs no field check'
finding: 'Defense in depth: a future caller of UpdateEntity on a gated handle would skip both checks.'
severity: nit
resolution: Only cli/restore calls it today, on the operator surface. Out of scope for this ticket.
reason: 'Deferred: only cli/restore calls UpdateEntity today, on the operator surface where the user can edit files directly. Revisit when a request-driven caller of UpdateEntity on a field-gated handle is added.'
status: deferred
---
