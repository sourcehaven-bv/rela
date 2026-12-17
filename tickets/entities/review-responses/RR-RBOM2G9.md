---
id: RR-RBOM2G9
type: review-response
title: Cleanup after a script shares its expired time limit
finding: When storing takes the full minute, the cleanup fails at once and a submitted run is reported as failed.
severity: minor
resolution: The cleanup has its own time limit and checks whether the changeset was submitted.
status: addressed
---
