---
id: RR-E40VYQU
type: review-response
title: An older binary misreads the new trigger token
finding: tokenHops cuts at the first slash, so the hop bound would reset in a rolling deploy.
severity: significant
resolution: The changeset id sits before the only slash.
status: addressed
---
