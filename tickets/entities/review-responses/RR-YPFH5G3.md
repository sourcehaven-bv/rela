---
id: RR-YPFH5G3
type: review-response
title: 'Design: Counter rows cannot be renamed in the same transaction'
finding: Migration steps commit in batches, and the target type can already have a counter.
severity: significant
resolution: The plan merges counters in a transaction of their own that can run twice. A split rename keeps the source counter.
status: addressed
---
