---
id: RR-3BRZKA4
type: review-response
title: Wildcards and =~ on typed lists stored as text stop working
finding: days=2026-* matched a date stored as text and is now an error, as it is for one date.
severity: significant
resolution: Kept, because the result depended on how the value was stored. The guide and the PR say so.
status: addressed
---
