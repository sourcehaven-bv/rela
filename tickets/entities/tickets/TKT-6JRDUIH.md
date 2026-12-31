---
id: TKT-6JRDUIH
type: ticket
title: Split mcp.Deps into ReadDeps and WriteDeps
kind: chore
priority: medium
effort: s
started: "2026-12-23"
completed: "2026-12-23"
status: done
---

## Description

`mcp.Deps` had 22 exported fields, above the plimsoll limit of 20, and carried a
`//plimsoll:max-fields=22` directive. Its fields are now grouped by what they
give the server. Part of TKT-N0IKN9.

- `ReadDeps`: the gated readers and the worlds they read in.
- `WriteDeps`: the entity writer and the proposal writer.

`Deps` keeps 14 fields and the directive is gone. `NewServer` rejects the same
missing collaborators as before; its messages now name the new path, such as
`Deps.Reads.Store`. The archguard rule for literals without `World` now checks
`mcp.ReadDeps`.
