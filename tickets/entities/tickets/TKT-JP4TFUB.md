---
id: TKT-JP4TFUB
type: ticket
title: Group the rela commands into embedded kong structs
kind: refactor
priority: medium
effort: s
completed: "2026-12-24"
status: done
---

## Description

The kong root `CLI` in `internal/cli/kong.go` had 56 exported fields, held by a
plimsoll directive (TKT-N0IKN9). The commands move into groups embedded with
`embed:""`, such as `EntityCommands` and `HistoryCommands`. Commands, flags and
help texts stay the same, in the same order.

This is step 1 of TKT-YJDD7C. Step 2, the package-level invocation state, stays
open there.
