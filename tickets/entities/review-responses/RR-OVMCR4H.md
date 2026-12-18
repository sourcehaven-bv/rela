---
id: RR-OVMCR4H
type: review-response
title: An op on an entity that an earlier delete takes along is planned
finding: Deleting an owner deletes the entities it owns. A later op on one of those was not refused.
severity: minor
resolution: Left to the apply, which must fail that op; the requirement is on TKT-A00VEE0. Documented in the package AGENTS.md under Planning a changeset op.
status: addressed
---
