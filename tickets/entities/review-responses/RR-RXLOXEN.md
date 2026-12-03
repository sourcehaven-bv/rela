---
id: RR-RXLOXEN
type: review-response
title: selectView ok result is redundant
finding: The entity type is checked before; so the ok return and its 404 were dead.
severity: minor
resolution: selectView returns (ViewConfig, error).
status: addressed
---
