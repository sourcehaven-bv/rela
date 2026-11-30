---
id: RR-82XZV9N
type: review-response
title: Refusing direct writes breaks copy/convert/relation-set paths
finding: A row-derived refusal rule either refuses copy (copy.go) and convert (conversion_flow.go) or misses them; convert can move edges to a type without the rows property.
severity: significant
resolution: Dropped the refusal rule. Derived edges are ordinary relations; the sync is diff-based and only adds or removes edges for cells that changed.
status: addressed
---
