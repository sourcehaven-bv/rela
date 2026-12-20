---
id: RR-DJK1RE1
type: review-response
title: Raw JSON numbers with trailing zeros differ per backend
finding: pg jsonb keeps 1.50 at scale 2 where Go reads float 1.5.
severity: minor
resolution: Places is fixed from the schema, so the scale no longer comes from the data.
status: addressed
---
