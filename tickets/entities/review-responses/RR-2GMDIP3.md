---
id: RR-2GMDIP3
type: review-response
title: 'Security: headless relay rule must cover tenant mode'
finding: 'Tenant mode builds its own relay; the plan only covered the single-project router.'
severity: minor
resolution: 'Both paths go through buildApp, which enables collab only with WithCollab; tenant relays use the same build id.'
status: addressed
---
