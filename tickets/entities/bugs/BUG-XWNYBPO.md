---
id: BUG-XWNYBPO
type: bug
title: Cardinality finding names an inverse id without its relation
description: A required incoming relation declared through an inverse id is reported under the inverse id alone, which users cannot find in the schema.
priority: medium
status: backlog
---

## Description

When a required incoming relation is declared through an inverse id, the
cardinality finding names only the inverse id (`internal/schema/cardinality.go`,
`relationLabel`). The bound is declared as `min_incoming`/`max_incoming` on the
canonical relation, so users looking for it find nothing under that name. JSON
and MCP report the inverse id as `RelationType`, which is not a relation type.

## Expected

- The message keeps the subject's reading and names the owning relation:
"must have at least 1 'part_of' relation(s) (inverse of 'contains'), has 0".
- `RelationType` in JSON and MCP is the canonical relation name; a new
`inverse` field carries the inverse id when the finding is about it.
