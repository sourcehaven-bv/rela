---
id: RR-BRZPFZ9
type: review-response
title: Staging tarball no longer holds the UI binary
finding: staging-build now ships rela-server-postgres only.
severity: significant
reason: The web UI and its server binary now live in the rela-deck repository. That repository builds rela-deck-postgres for staging. Pointing staging at it is an operator rollout outside this repository.
status: deferred
---
