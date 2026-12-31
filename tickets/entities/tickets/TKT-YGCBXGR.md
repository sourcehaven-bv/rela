---
id: TKT-YGCBXGR
type: ticket
title: 'Sequence property: assign readable numbers such as INV/2026/0042 on create'
kind: enhancement
priority: medium
effort: l
started: "2026-12-21"
completed: "2026-12-22"
status: done
---

## Description

Add a property that holds a readable, automatically assigned number, such as
`INV/2026/0042`. The schema declares its format and when the count restarts. The
idea comes from Odoo's `ir.sequence`.

`id_type: sequential` already mints ids such as `ADR-001`. It does not cover
this need, because:

- the number is the entity id, so a type cannot have a stable random id and a
readable number;
- the format is fixed to a prefix and a number, and an id cannot contain `/`;
- the count never restarts, for example per year;
- the next number is the highest stored id plus one, with no declared
guarantee about gaps or reuse.

## Example

```yaml
entities:
  invoice:
    id_type: short
    id_prefix: INV-
    properties:
      number:
        type: string
        sequence:
          format: "INV/{year}/{number:4}"
          reset: year
```

The exact schema keys are settled in planning.
