---
id: BUG-J788RRX
type: bug
title: Relation grants from roles that cannot write the edge widen the verdict
description: 'A passing relations: grant from a conferred or verbless role cancels a global role''s restriction although the write gate does not count that role.'
priority: medium
status: backlog
---

## Description

`relationVerdicts` (internal/affordances/resolver.go) folds every row role's
passing `relations:` grant into the union through `relationAccumulator.observe`.
It does not check that the role is global or that it holds the matching verb on
the source. The relation write gate counts global roles only.

So a role that cannot write an edge alone can still cancel another role's
restriction. Example: global role A holds `create` on `ticket` and lists `cites`
with `create: false`. Role W is conferred by a role relation, or holds read
only, and lists `cites` with no `create:` key, so create defaults to true. W's
grant makes `cites` creatable, and A's verb passes the gate. The principal
creates the edge, although neither role allows it alone.

BUG-826XOX applied the global-and-verb rule to roles that do not list the
relation type (the lifts). This bug is the same rule for roles that do list it.
It predates BUG-826XOX.

## Expected

A listed grant counts toward create, remove or meta writes only when its role is
global and holds `create`, `delete` or `update` on the source, on the faces the
write gate asks about. Decide first whether operators rely on a conferred role's
`relations:` grant to widen a global role's restriction; if so, record the
decision instead.
