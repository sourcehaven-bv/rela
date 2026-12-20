---
id: RR-CRKSI3K
type: review-response
title: Dashboard query cards run through /_search
finding: 'The design treated dashboard query: cards as exempt operator config, but the SPA runs them through /api/v1/_search, so they are this edge.'
severity: significant
resolution: Cards are gated like caller queries; configuredFieldUses warns at load for each card term or sort key on a property a role can hide (dashboardQueryFieldUses); docs state the 400.
status: addressed
---
