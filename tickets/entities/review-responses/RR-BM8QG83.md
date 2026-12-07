---
id: RR-BM8QG83
type: review-response
title: Document cache files have no retention
finding: The .md file, like the existing HTML file, is never removed when superseded or on entity delete or purge.
severity: minor
reason: Pre-existing for the HTML cache and shared by both files; tracked as BUG-AL635H2 with a measure. Both are internal operational data, not exported.
status: deferred
---
