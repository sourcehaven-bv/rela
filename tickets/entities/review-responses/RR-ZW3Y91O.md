---
id: RR-ZW3Y91O
type: review-response
title: Copied content survives when an id is also proposed
finding: An entity renamed to an id that the changeset also creates counted as the caller's own new entity, so its copy was not erased.
severity: critical
resolution: Each end stores which create of the changeset it builds on. Ids are no longer compared for that.
status: addressed
---
