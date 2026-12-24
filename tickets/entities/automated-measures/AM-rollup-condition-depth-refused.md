---
id: AM-rollup-condition-depth-refused
type: automated-measure
title: 'Test: a roll-up condition over the depth cap is refused'
description: Runs on every store backend. For each kind of roll-up condition, one level over the cap answers ErrInvalidQuery and the cap itself is accepted.
kind: test
location: internal/store/storetest/rollup_depth.go runRollupConditionDepthTests
status: active
---
