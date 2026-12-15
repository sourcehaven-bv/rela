---
id: RR-G48NQL2
type: review-response
title: A new face of an existing entity skips its sibling faces
finding: A create judged only the row being created. An identity edge belongs to every face, so a caller could add a face that passes a `when:` and get an edge the stored face refuses.
severity: significant
resolution: One source function judges the new row, the readable stored siblings and, when a declared face may be hidden, the unconditional verdict.
status: addressed
---
