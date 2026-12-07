---
id: RR-76CST3I
type: review-response
title: Staging build did not check rela-deck-postgres
finding: Staging is where the deployment switch is tried first but only rela-server-postgres was checked for the SPA.
severity: significant
resolution: The staging check now verifies both binaries.
status: addressed
---
