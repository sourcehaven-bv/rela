---
id: TKT-0G643BE
type: ticket
title: Ignore archplan agent state
kind: chore
priority: low
effort: xs
started: "2026-11-30"
completed: "2026-11-30"
status: done
---

## Description

archplan writes per-session agent state to `.archplan/agents/`. The files show
up as untracked in every worktree. Add `agents/` to `.archplan/.gitignore`.
