---
id: RR-QGMQNOT
type: review-response
title: 'Design review: raw audit records would leak to httpapi'
finding: Computing values outside visibility needs ungated records.
severity: significant
resolution: All gating and value selection run in visibility.EntityChanges; httpapi passes config and the source.
status: addressed
---
