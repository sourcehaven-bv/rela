---
id: TKT-Y788F7G
type: ticket
title: Drop the plimsoll exemption rules from the docs
kind: chore
priority: low
effort: xs
completed: "2026-12-24"
status: done
---

## Description

All `//plimsoll:max-*` directives are gone (TKT-N0IKN9). AGENTS.md and the
justfile still described grandfathered types and pinned counts. They now say
that no type is exempt and that a type over a line must be split. One code
comment and one Archplan baseline reason named things that no longer exist.
