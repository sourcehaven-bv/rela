---
id: TKT-JOL60EZ
type: ticket
title: Cardinality finding states an incoming bound without an inverse id
kind: enhancement
priority: low
effort: xs
started: "2026-12-13"
completed: "2026-12-13"
status: done
---

## Description

`CardinalityViolation.Message()` (`internal/schema/cardinality.go`) gives a
broken `min_incoming` and a broken `min_outgoing` bound the same sentence when
the relation declares no separate inverse id. On a relation whose type is on
both ends, the reader cannot tell which direction to add or remove. The same
holds for the two max bounds. Follow-up of RR-CYSUQYD.

## Expected

- An incoming bound without an inverse id says so:
"must have at least 1 'contains' incoming relation(s), has 0".
- An outgoing bound and a bound with an inverse id keep their wording.
- No JSON or MCP field is added or renamed; the MCP `message` shows the new sentence.
