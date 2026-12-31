---
id: TKT-XXW4RJE
type: ticket
title: Group the view keys of the data-entry config types
kind: refactor
priority: low
effort: s
started: "2026-12-24"
completed: "2026-12-24"
status: done
---

## Description

`List`, `Kanban`, `NavigationEntry` and `DashboardCard` in
`internal/dataentryconfig` were over the plimsoll limit of 20 exported fields
and carried a directive. Part of TKT-N0IKN9.

Their fields are now grouped by meaning in structs that are embedded inline, so
the keys in app.yaml and in the JSON stay the same. `TestInlineGroupsKeepKeys`
pins the keys and their order.
