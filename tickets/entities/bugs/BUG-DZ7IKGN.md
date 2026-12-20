---
id: BUG-DZ7IKGN
type: bug
title: CLI stores integer properties as text, so integer roll-ups skip them
description: The CLI stores an integer property written with -P as text; integer roll-ups read only JSON numbers and skip it.
priority: medium
status: backlog
---

## Description

`rela create task -P points=1` stores `points: "1"` (a string) for a property
declared `type: integer`. `canonicalizeStoredProps` canonicalizes decimals and
dates on write, not integers.

Integer roll-ups (`sum`, `min`, `max`, and `avg` from TKT-A2SOOZZ) read only
integral JSON numbers (`store.RollupNumber`); storetest pins that a string
number is skipped. So a project whose tasks were created with the CLI gets no
`sum: points` value at all.

## Reproduction

1. Schema: `project.sum_points: {type: integer, rollup: {via: has, sum: points}}`,
`task.points: {type: integer}`.
2. `rela create task -P points=1`, link it to a project.
3. `rela show PRJ-001` shows no `sum_points`.

## Fix direction

Store an integer in its stored form (a JSON number) on every write, as decimals
and dates are, and migrate legacy text values.
