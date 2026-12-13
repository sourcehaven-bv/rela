---
id: TKT-ZG35Z05
type: ticket
title: related() and flow runs over a conditionally read type
kind: enhancement
priority: medium
effort: m
started: "2026-12-13"
completed: "2026-12-13"
status: done
---

## Description

Since TKT-3X3P163 a role can read a type under a `when:` on the row. A
`related(...)` condition that crosses into such a type, and the tasks of a flow
run over it, match nothing for that user (`internal/acl/traversal.go`,
`foldHop`). That is safe, but a user loses grants and tasks they should have.

Fold the conditional branches of the read query into the hop, so a traversal
follows exactly the rows the user reads.
