---
id: RR-RFEC3IH
type: review-response
title: Store-wide changeset cap not serialized
finding: A per-proposer advisory lock does not serialize creates by different proposers.
severity: critical
resolution: Create locks one changeset_counters row in pg, covering both caps with one lock order.
status: addressed
---
