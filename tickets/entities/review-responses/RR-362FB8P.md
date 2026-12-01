---
id: RR-362FB8P
type: review-response
title: updateSummary splits joined names
finding: changedPropertyNames returns a joined string that updateSummary splits again.
severity: nit
reason: Shared helper used by relation audit too; small cleanup for later.
status: deferred
---
