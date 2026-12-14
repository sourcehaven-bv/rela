---
id: AM-past-gate-tells-reused-id
type: automated-measure
title: 'Test: a relation of a later entity does not open the past of an earlier one'
description: 'A conformance case runs every relation form of the read gate at a past instant against an id that another entity took since, on each SQL backend and the reference evaluator (BUG-FMNA8LT).'
kind: test
location: internal/store/storetest/instant.go (ACLGateTellsAReusedIDApart)
status: active
---
