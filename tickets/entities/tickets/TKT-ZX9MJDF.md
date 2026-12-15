---
id: TKT-ZX9MJDF
type: ticket
title: Correct the viewConditions field godoc on a nil compiler
kind: chore
priority: low
effort: xs
started: "2026-12-15"
completed: "2026-12-15"
status: done
---

## Description

The godoc of the `viewConditions` field in `internal/httpapi/app.go` says a nil
compiler makes every view behave as before conditions existed and show a
superset, and that a condition that does not compile is a startup error. In fact
a list, kanban or traverse step that declares a condition fails closed in both
cases: a list or kanban answers HTTP 500, a traverse step HTTP 422. `rela
validate` refuses a condition that does not compile; the server logs it and
starts. Related to GitHub issues 455 and 456.

## Acceptance criteria

1. The godoc states what happens when the compiler is nil or a condition does not compile.
2. No behaviour changes.
