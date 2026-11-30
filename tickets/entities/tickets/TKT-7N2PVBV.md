---
id: TKT-7N2PVBV
type: ticket
title: 'Rows: weighted roll-ups'
kind: enhancement
priority: medium
effort: m
started: "2026-11-30"
completed: "2026-11-30"
status: done
---

## Description

Add a roll-up that multiplies two fields per row before summing (for example
quantity times price), and a scale factor such as servings.

Follow-up to TKT-0VGEGH3 (FEAT-PULEF9Y, research RES-M4RSM7A).

## Design

Schema: a rows `sum` roll-up takes two optional keys.

```yaml
total:
  type: decimal
  rollup: {rows: lines, sum: price, times: qty, scale: servings}
```

- `times`: one row field, or a list of at most three row fields, of type integer or decimal.
Each row contributes `sum × times…`. A row where any factor is missing or not a
number is skipped, as a missing `sum` cell is today.
- `scale`: a stored integer or decimal property of the same entity (not a
roll-up or computed property). The total is multiplied by it once. No scale
value means no roll-up value.
- Only with `rows` and `sum`. The loader rejects them elsewhere.
- Type: the roll-up is decimal if any factor is decimal, otherwise integer; the
declared type must match.

Precision: exact `big.Rat` arithmetic. A product's scale is the sum of its
factors' scales; the result is printed at the largest product scale. Integer
results with no int64 value have no value (as today), never wrap.

Gating: `columnShown` also requires the `scale` property to be shown on the row.
Row fields are part of the rows property, already gated. The scale value is read
from the same raw stored entity as the rows; an inaccessible scale property
means no value.

## Test plan

- rollup: compile errors (bad field, wrong type, mismatched result type,
scale not a number property); RowsValue products, decimal scale, skipped rows,
int64 overflow, missing scale.
- metamodel: times/scale rejected without rows+sum.
- visibility: roll-up withheld when scale is hidden.
