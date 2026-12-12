---
id: RR-NQWIXHR
type: review-response
title: List capped without a cursor
finding: Rows beyond the cap are unreachable, and the export would lose changesets.
severity: significant
resolution: Keyset pagination on (Created, ID) with a next cursor; the export iterates pages.
status: addressed
---
