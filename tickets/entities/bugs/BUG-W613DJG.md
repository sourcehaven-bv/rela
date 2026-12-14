---
id: BUG-W613DJG
type: bug
title: Roll-up plan tests fail when autovacuum runs during the test
description: TestRollupSiblingsExplainBudget fails now and then with 313 page reads against 279. It blocks merges.
priority: high
effort: xs
why1: The test compared the page reads of a vacuumed small database with those of a large one that was not vacuumed yet.
why2: Autovacuum runs once a minute. It can reach the small tables between seeding and measuring and miss the large ones.
why3: The fixture ran ANALYZE for the planner but left the vacuum state to chance. An index-only scan reads fewer pages after a vacuum.
why4: The first failure was closed as planner variance (sourcehaven-bv/rela#210). Equal counts on every failure were not seen as a sign of a fixed cause.
why5: Tests that compare measured costs depend on background work of the database, and nothing says that a fixture must fix that state.
prevention: The shared fixture turns autovacuum off, so all roll-up plan tests measure one state.
started: "2026-12-13"
completed: "2026-12-13"
status: done
---

## Description

The roll-up plan tests seed two databases of different sizes and compare how
many pages the same query reads. At most 10% more is allowed.

The query uses index-only scans. After a vacuum, such a scan skips the table
page. Autovacuum runs once a minute, so it can reach the small tables before the
measurement and miss the large ones. The test then compares two different
states.

## Reproduction

Pages read by the query on Postgres 18:

| State | 3,000 rows | 9,000 rows |
| --- | --- | --- |
| As seeded | 318 | 318 |
| After a vacuum | 277 | 279 |

A test that waits for two minutes after seeding goes from 318 to 277 by itself.
The same happened in sourcehaven-bv/rela#210 and sourcehaven-bv/rela#430.
