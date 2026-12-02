---
id: RR-0RRAM8W
type: review-response
title: 'Design: ctx does not reach every path'
finding: 'The tenant subcommand, tenant mode, startup checks and the signal path need ctx; cancel must return 0.'
severity: significant
resolution: 'ctx reaches runTenant, runTenantMode, newTenantHost, refuseTenantDeployment, newServer and serveUntilSignal; ctx.Done shuts down gracefully and Main returns 0.'
status: addressed
---
