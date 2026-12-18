---
id: RR-W9U7GQQ
type: review-response
title: A rename onto a deleted id keeps the insert time
finding: The insert time of the live row does not say since when it has held the id.
severity: critical
resolution: Rows keep id_since, set by an insert and by a rename. Covered by FEAT-7 and FEAT-9 in the test.
status: addressed
---
