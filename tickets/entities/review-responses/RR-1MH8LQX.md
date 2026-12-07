---
id: RR-1MH8LQX
type: review-response
title: Migration conflict handling depends on Detect
finding: A Detect that keeps reporting conflicts would make MigrateBytes fail the load; non-map targets were not covered.
severity: minor
resolution: 'Decision 6: per-key Detect, false when only conflicts remain; non-map targets count as conflicts.'
status: addressed
---
