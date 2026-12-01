---
id: RR-OW48WKH
type: review-response
title: 'Design: WithUI shape differs from DEC-QN21QLD'
finding: 'The design added a four-field WebUI struct; the decision fixes WithUI(uihost.Builder).'
severity: significant
resolution: 'WithUI(uihost.Builder) as decided; build id and tenant shell are added options (WithCollab, WithTenantShell), as the compatibility policy allows; the SPA check runs in cmd/rela-server.'
status: addressed
---
