---
id: RR-URU1ASA
type: review-response
title: 'Design review: combined groups split across pages'
finding: A page could end mid-group and the cursor would split it.
severity: significant
resolution: Groups close only on a non-joining shown record; the cursor is the oldest member seq; same trigger kind required. A cut at the scan cap is documented.
status: addressed
---
