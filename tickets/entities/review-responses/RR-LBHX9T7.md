---
id: RR-LBHX9T7
type: review-response
title: History has no lineage key to delete by
finding: Lineage is rebuilt by a recursive CTE over rename rows. A per-lineage delete would wipe a recreated entity and merge lifecycles; rename rows are fences for reused ids.
severity: critical
resolution: Rules now work per lifecycle bounded by delete and rename rows; recreated ids untouched; rename rows and newest rows kept; conformance cases listed.
status: addressed
---
