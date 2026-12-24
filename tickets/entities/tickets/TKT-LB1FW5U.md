---
id: TKT-LB1FW5U
type: ticket
title: Split the graph trace bindings out of lua.Runtime
kind: chore
priority: medium
effort: xs
started: "2026-12-24"
completed: "2026-12-24"
status: done
---

## Description

`lua.Runtime` has 38 methods, close to the plimsoll limit of 40. The three graph
trace bindings (`rela.trace_from`, `rela.trace_to`, `rela.find_path`) now live
on their own `traceBindings` type, like the cache and elevation bindings.
`Runtime` has 35 methods. Part of TKT-N0IKN9.
