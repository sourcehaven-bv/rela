---
id: TKT-TQA8OVD
type: ticket
title: Split flowcfg.Flow and its loader, and flowview.Run
kind: chore
priority: medium
effort: s
completed: "2026-12-24"
status: done
---

## Description

Two types in `internal/flowcfg` and one in `internal/flowview` were above the
plimsoll limits and carried a directive. Part of TKT-N0IKN9.

- `flowcfg.Flow`: its states, initial state and forks move to an embedded
`stateGraph`. `Flow` keeps 16 exported methods of its own.
- `flowcfg.loader`: problem reporting moves to `report`, `outputs:` to
`outputLoader`, `outside_edits:` to `editLoader`, and templates to
`templateCompiler`.
- `flowview.Run`: the embedded groups `FlowVersion` and `Position` replace seven
fields. `Place` uses the same `Position`. The JSON is unchanged, and
`TestRun_WireShape` pins its keys and their order.

The directives are gone.
