---
id: BUG-FQD2OFE
type: bug
title: A roll-up condition over the relation depth cap is cut off silently
description: On the SQL backends a roll-up runs its conditions without the shape check, so a relation depth above the cap is cut off instead of refused.
priority: low
why1: buildRollupSQL renders the condition queries inline and cuts a depth above the cap to the cap.
why2: Rollup checked the shape of the gates only, not of Require, PickRequire and the Counts of along and siblings nodes.
why3: TKT-VAD46Q made every graph query entry point refuse the depth, and did not list the queries a roll-up carries as conditions.
why4: The reference implementation runs each condition as its own query, so it refused them already and looked correct.
why5: The conformance suite had no case that compares the backends on a condition above the cap, so nothing showed that they differ.
prevention: One function checks every query and condition of a roll-up, and both SQL backends call it. Conformance cases run on all backends for each kind of condition.
started: "2026-12-23"
completed: "2026-12-24"
status: done
---

## Summary

Issue 640. A roll-up carries conditions that say which rows count: `Require` and
`PickRequire`, and `Counts` on the nodes of an along or siblings walk. Postgres
and SQLite render them inside the roll-up statement. Neither checked them
against `store.MaxRelationDepth`. The builder then cut the depth to the cap and
raised no error, so the answer could be wrong. The Go reference refuses the same
query.

No production caller goes above the cap.

## Fix

`graphquerynaive.CheckRollupShape` checks every gate and condition of a roll-up.
Both SQL backends call it, and so does the roll-up leaf in a Where tree on
Postgres.
