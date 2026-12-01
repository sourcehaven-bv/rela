---
id: RR-EPWFFIX
type: review-response
title: 'Design: WithLocalUser with non-JWT identity sources'
finding: principal-header and tenant proxy would fall back to system user.
severity: significant
resolution: Fallback exists only on OpenLocal, which takes no network identity settings.
status: addressed
---
