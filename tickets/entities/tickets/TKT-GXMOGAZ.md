---
id: TKT-GXMOGAZ
type: ticket
title: 'Validation relations: rule counts content edges on every face'
kind: enhancement
priority: low
effort: s
started: "2026-12-13"
completed: "2026-12-13"
status: done
---

## Description

`internal/validationgraph/validationgraph.go` counts the `relations:` rule by
subject id with no tail-face filter, and `internal/validation/graph.go`
documents that edges on several faces are each counted. ACL grant and transition
`when:` conditions now count identity edges plus the judged face's
content-scoped edges (TKT-V50AVOO). Decide whether the validation rule follows
the same rule, so one relation claim means the same on every surface.
