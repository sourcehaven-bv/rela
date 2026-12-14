---
id: RR-NAW3D45
type: review-response
title: as_of reads judge branch props on the historical row
finding: pgstore/sqlite/naive as-of reads keep the candidate row at the instant; branch props would test the past value, so a row made private can be read as it was. Render against the live row.
severity: significant
resolution: Branch predicates read today's row under a read instant (TKT-FUW942A).
status: addressed
---
