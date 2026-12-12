---
id: TKT-8HYMJN6
type: ticket
title: Batch the read check on relation endpoints in rename and delete
kind: enhancement
priority: medium
effort: m
started: "2026-12-12"
completed: "2026-12-12"
status: done
---

## Description

On rename and delete, `edgeVisibility.load`
(`internal/entitymanager/hiddenedges.go`) checks whether the caller may read
each endpoint of each incident relation. It reads the endpoint headers in one
query, then asks `PermitsReadFace` once per row. Under a grant that depends on
relations that is one store query per row (RR-1XBLRL).

## Approach

- **Store**: a `MatchingFacesByType` method that checks one gate query per type
against one id set in a single call. pgstore and sqlitestore answer it in one
SQL statement; fsstore and memstore loop over the types.
- **acl**: `Declarative.ReadableFacesByType(ctx, idsByType)` resolves the bound
`Request` and builds each type's gate query. Types with a global grant or no
grant need no query; the rest go to the store in one call.
- **entitymanager**: `faceReadGate` becomes the batch method. `load`, `seed`,
`readableRows` and `visibleEndpoint` use it.

## Acceptance

- A `storetest.Counting` budget test shows the store calls of a delete under a
relation-scoped grant are the same with 10 and 50 relations.
- `hidden_write_errors_test.go` stays green.
- Every backend passes a conformance test for the new store method.
