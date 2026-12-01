---
id: RR-PWO708L
type: review-response
title: 'Git token field reachable through uiconf.Config'
finding: 'dataentryconfig.Config.Git.Token is an exported field the UI can read.'
severity: significant
reason: 'Moving the token out of dataentryconfig is its own change; follow-up ticket filed. The guard allowlists that one field with the ticket id so it cannot grow.'
status: deferred
---
