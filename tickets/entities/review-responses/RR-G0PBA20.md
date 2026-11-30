---
id: RR-G0PBA20
type: review-response
title: Cell widgets need a property name for enum labels
finding: SelectWidget resolves labels by property name; a cell has no top-level property.
severity: minor
resolution: Pass the field def (which carries labels) and the field name as propertyName; labels come from the def.
status: addressed
---
