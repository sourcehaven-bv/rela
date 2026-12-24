---
id: TKT-KLATQN4
type: ticket
title: Remove plimsoll directives from types within the default limit
kind: chore
priority: medium
effort: xs
started: "2026-12-23"
completed: "2026-12-23"
status: done
---

## Description

docRuntime, lua.Runtime, mcp.Server and entitymanager.Manager are within the
default plimsoll limit of 40 methods. Remove their `//plimsoll:` directives and
the count history in their comments, and correct comments that cite the
directives. Part of TKT-N0IKN9.
