---
id: BUG-J788RRX
type: bug
title: Relation grants from roles that cannot write the edge widen the verdict
description: A role unable to write a relation can widen another role's grant.
priority: medium
why1: Listed grants count independently of the source verb.
why2: The accumulator receives only predicate and row checks.
why3: Global verb checks apply only to unlisted operations.
why4: The two paths used different eligibility rules.
why5: Tests covered lifts but missed listed grants.
prevention: Use the same global and source verb checks for both paths.
started: "2026-12-20"
completed: "2026-12-20"
status: done
---

## Description

`relationVerdicts` (internal/affordances/resolver.go) folds every row role's
passing `relations:` grant into the union through `relationAccumulator.observe`.
It does not check that the role is global or that it holds the matching verb on
the source. The relation write gate counts global roles only.

So a role that cannot write an edge alone can still cancel another role's
restriction on that edge, which neither role allows on its own.

BUG-826XOX applied the global-and-verb rule to roles that do not list the
relation type (the lifts). This bug is the same rule for roles that do list it.
It predates BUG-826XOX.

## Expected

A listed grant counts toward create, remove or meta writes only when its role is
global and holds `create`, `delete` or `update` on the source, on the faces the
write gate asks about. Decide first whether operators rely on a conferred role's
`relations:` grant to widen a global role's restriction; if so, record the
decision instead.
