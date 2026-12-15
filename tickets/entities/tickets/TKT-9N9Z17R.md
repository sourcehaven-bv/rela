---
id: TKT-9N9Z17R
type: ticket
title: Flow run read gate for inherited subject reads
kind: enhancement
priority: medium
effort: m
status: backlog
---

## Description

TKT-BC5G8RP gates a `_flow-run` by its subject through `_carries`. The gate
folds each subject type's read query into an endpoint predicate. An endpoint
predicate cannot carry the `inherit_roles_through` expansion, so the gate drops
it (`directOnly`). A reader who reaches a subject only through an ancestor does
not see its runs. This fails closed but hides runs a reader should see.

`related(...)` refuses a type read through such a role for the same reason.

Make endpoint predicates carry nested inheritance on every backend, with
storetest conformance, and drop the fallback. Branch disjunctions
(`EndpointPredicate.Any`) came with TKT-ZG35Z05.
