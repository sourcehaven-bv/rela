---
id: RR-79NFUIP
type: review-response
title: No job timeouts
finding: The npm jobs could hang until the default 6 hours.
severity: nit
resolution: timeout-minutes 15 for npm-pack and 5 for npm-publish.
status: addressed
---
