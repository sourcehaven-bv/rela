---
id: BUG-XWNYBPO
type: bug
title: Cardinality finding names an inverse id without its relation
description: A required incoming relation declared through an inverse id is reported under the inverse id alone, which users cannot find in the schema.
priority: medium
why1: The checker stores the inverse id in RelationType for an incoming bound, and Message() prints only that name.
why2: The inverse id was chosen so the sentence reads from the subject's side, but the field doubled as the machine name of the relation.
why3: One field carried two meanings (display name and declaring relation), so neither the message nor the JSON could name both.
why4: The shared checker (TKT-CICJSN) adopted the inverse wording for all surfaces without a test that the user can find the bound from the message.
why5: Findings are not checked for being traceable to the schema key that declares them.
prevention: RelationType is always the declaring relation and Inverse is separate; a Message() test pins that an inverse finding names its relation.
started: "2026-12-12"
completed: "2026-12-12"
status: done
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
