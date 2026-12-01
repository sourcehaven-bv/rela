---
id: RR-VZ58I9E
type: review-response
title: Moved handlers must load state once per request
finding: 'Design: the settings and export handlers read the schema; repeated State() calls can observe two snapshots.'
severity: significant
resolution: 'Addressed: each handler calls h.state() once and reuses the value.'
status: addressed
---
