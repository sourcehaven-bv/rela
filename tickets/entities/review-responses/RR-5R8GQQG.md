---
id: RR-5R8GQQG
type: review-response
title: Section forgery across writers not covered
finding: The append_section guard is per hook; another hook, feed, trigger or script appending to an entity this hook created can land in a producer-written heading.
severity: minor
resolution: 'Addressed: limit documented in docs/webhooks.md; same accepted limit as feed subscriptions.'
status: addressed
---
