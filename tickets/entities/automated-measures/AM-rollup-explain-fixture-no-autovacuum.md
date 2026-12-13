---
id: AM-rollup-explain-fixture-no-autovacuum
type: automated-measure
title: The roll-up plan tests compare tables in the same vacuum state
description: seedAlongFixture turns autovacuum off for the seeded tables, so the page budgets of every roll-up plan test compare two databases in the same state.
kind: test
location: internal/store/pgstore/rollup_along_explain_test.go (seedAlongFixture)
status: active
---
