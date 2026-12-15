---
id: TKT-MIY6VLB
type: ticket
title: related() without type= on a union-target relation
kind: enhancement
priority: low
effort: m
started: "2026-12-12"
completed: "2026-12-12"
status: done
---

## Description

`related(entity, 'rel')` without `type=` is refused when the relation's far side
declares several types (`resolveHopTarget` in
`internal/predicatefns/traversal.go`). Authors must write `related(entity,
'rel', {type='A'}) or related(entity, 'rel', {type='B'})`.

The refusal protects the typing of property constraints, the ACL gate (one read
query per landing type) and index derivation. Without property constraints only
the last two apply, and both work per type.

## Proposal

On the last hop, with no property constraints, resolve an untyped hop on a union
target to one hop per target type. Each hop is gated and answered on its own;
the answers are ORed.

- `relresolve` answers each type through its own gate and ORs the result.
- `queryplan.LowerCondition` lowers it to an `or` of per-type leaves.
- `queryplan.LowerScope` (`visible:` `when:`) refuses it and points to `type=`,
since a `visible:` condition admits no `or`.
- Index derivation derives none: there is no property constraint, so nothing to index.
- An intermediate union hop and a union hop with property constraints stay
refused.
