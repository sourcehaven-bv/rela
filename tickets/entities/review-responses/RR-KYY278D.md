---
id: RR-KYY278D
type: review-response
title: 'Design: diff cost unbounded'
finding: Myers on a 256 KiB body with no caps, run on every view.
severity: significant
resolution: Caps on lines, hunks and edit distance (line and word pass); Check only on a detail page; worst-case benchmark.
status: addressed
---
