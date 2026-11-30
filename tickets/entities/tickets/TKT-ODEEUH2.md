---
id: TKT-ODEEUH2
type: ticket
title: Lua hook runtime mode for before-save hooks
kind: enhancement
priority: medium
effort: m
started: "2026-11-30"
completed: "2026-11-30"
status: done
---

## Description

Add a hook runtime mode to `internal/lua` for before-save hooks (RES-CMIRNKV,
revised Option C). Build it on `lua.NewSandbox`, with no rela bindings and no
capabilities.

- Create a fresh state on every call. Do not pool states: the `string`, `table` and `math` tables and the string metatable are shared and writable (design review C1).
- Remove `getfenv`, `setfenv`, `collectgarbage` and `require` (C2).
- Remove `string.find`, `string.match`, `string.gmatch` and `string.gsub`. Lua patterns run as one Go call that ignores the deadline and can backtrack (C4).
- Add RE2 helpers `re.find` and `re.replace`. Patterns must be string literals, extracted and compiled when the project loads.
- Cap every string passed in at 64 KiB, and cap every helper result.
- Run each call under a 20 ms ctx deadline, keep the registry cap, and keep the existing caps on built strings (C5).
- Inputs: `entity` and `old_entity` (nil on create) as tables of stored string forms, with lists as arrays of strings. Rows, files and external refs are not passed in (C7).
- Output: the changed table, or a refusal raised with `error(msg)`. Cap the refusal message at 500 characters and strip CR and LF (C9).

## Acceptance

- A test proves that a value written in call N is not visible in call N+1, through globals, through library tables or through the string metatable.
- Tests show that each removed function is nil.
- A test shows that a non-literal RE2 pattern is refused.
- A busy loop ends at the deadline. An input over the cap is refused.
- A benchmark records the cost per call (about 0.1 ms is expected).
