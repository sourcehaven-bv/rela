---
id: TKT-83WPZQ3
type: ticket
title: Answer the read paths' per-type row gate in one store call
kind: enhancement
priority: medium
effort: m
started: "2026-12-12"
completed: "2026-12-12"
status: done
---

## Description

TKT-8HYMJN6 added `store.GraphQueryer.MatchingFacesBatch` and
`acl.ReadableFacesByType`: one store call answers the row gate for ids of
several types. The read paths still ask `ReadableFacesMany` once per distinct
type, so a set of rows over T relation-scoped types costs T round trips:

- `visibility.Resolver.EndpointsReadable` / `EndpointsReadableErr` (`endpoints.go`)
- `visibility.PolicyReader.permittedFaces` (`policyreader.go`)
- `visibility/batch.go`
- `httpapi/conflict_gate.go`
- `affordances/rowrefs.go`

Move them to `ReadableFacesByType` through the `visibility.RowGate` seam, so
each costs one gate call whatever the number of types. Pin each with a
`storetest.Counting` budget test over several types.
