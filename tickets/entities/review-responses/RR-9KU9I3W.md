---
id: RR-9KU9I3W
type: review-response
title: Aliased entity types fall back to per-face
finding: WorldScope keys canonical type names; stored entities may carry an alias. Canonicalize with meta.ResolveAlias before resolving.
severity: minor
resolution: EntityRows takes canonical; wiring passes meta.ResolveAlias.
status: addressed
---
