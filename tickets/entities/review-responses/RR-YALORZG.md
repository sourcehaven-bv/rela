---
id: RR-YALORZG
type: review-response
title: 'Design: Every numbered create loads all soft-deleted rows'
finding: checkUniqueProperties calls ListMarked for any unique value, inside the write transaction.
severity: minor
reason: This already holds for every unique property. A fix belongs in the unique check itself, not in this ticket.
status: deferred
---
