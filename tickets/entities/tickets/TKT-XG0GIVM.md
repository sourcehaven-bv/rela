---
id: TKT-XG0GIVM
type: ticket
title: Correct the traverse step condition godoc on a failed compile
kind: chore
priority: low
effort: xs
started: "2026-12-15"
completed: "2026-12-15"
status: done
---

## Description

The godoc of `ViewTraverse.Condition` calls a condition that does not compile a
startup error, and `GUIDE-data-entry` says the server refuses it. In fact `rela
validate` refuses it, while the server logs it and still starts, and the view
answers HTTP 422 `view_execution_failed` with no rows (GitHub issue 456).

## Acceptance criteria

1. The godoc and the guide state what `rela validate`, the server and the view do.
2. No behaviour changes.
