---
id: AM-changeset-store-contract
type: automated-measure
title: The changeset store contract covers expiry and caps on both backends
description: Shared store tests for expiry on decisions and for caps that withdrawing cannot bypass.
kind: test
location: internal/proposals/proposalstest/proposalstest.go
status: active
---

The contract runs against the file and the postgres backend. It checks that a
withdrawn or stale changeset still counts against its proposer, that a decision
never stores a bad expiry, and that a claim extends the expiry.
