---
id: RR-S8SWTY5
type: review-response
title: Proposer identity and implicit joining mix clients
finding: Two clients of one user with different rights would share a changeset.
severity: significant
resolution: The identity covers principal type and scopes. HTTP never joins implicitly; stdio keeps one changeset per process.
status: addressed
---
