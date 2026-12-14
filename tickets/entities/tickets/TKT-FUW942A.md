---
id: TKT-FUW942A
type: ticket
title: Row properties in a graph query authorization branch
kind: enhancement
priority: high
effort: m
started: "2026-12-13"
completed: "2026-12-13"
status: done
---

## Description

`store.GraphBranch` is one alternative of the read gate that the ACL puts in a
`GraphQuery`. It can test the row's relations and its face. It cannot test the
row's own properties, so a role cannot read "only the rows where `privacy` is
`team`" inside the store query (TKT-3X3P163).

Add `GraphBranch.Props`, rendered by every backend. Each face row is judged on
its own values, before the world ranks the faces. Under a read instant the
condition reads today's row, like the relations of a branch (DEC-TDEF3GD).
