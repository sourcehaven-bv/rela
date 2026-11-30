---
id: TKT-SAUN05F
type: ticket
title: 'hooks: key in flows.yaml with load checks'
kind: enhancement
priority: medium
effort: s
started: "2026-11-30"
completed: "2026-11-30"
status: done
---

## Description

Add a `hooks:` key to `flows.yaml` that maps an entity type to a Lua file under
`scripts/` (RES-CMIRNKV). It depends on the hook runtime mode.

Load checks. Each is an error that stops the load, except where marked as a
warning:

- The file is missing, outside `scripts/`, or does not compile.
- The hook has a `capabilities:` or `allow_acl_bypass` key.
- An `re.*` pattern is not a literal, or does not compile.
- An entity type is unknown or managed by rela (`_` names), or is abstract.
- More than one hook is set for one type.
- **Warning:** the hook may assign a property that has a field rule in `acl.yaml` (C8).

On reload, a hook that does not compile fails the reload and keeps the previous
configuration, as `flows.yaml` already does (C10). `rela flow validate` and the
Configure review run the same checks.

## Acceptance

- `rela --project=tickets flow validate`-style tests cover each load error.
- A reload test with a broken hook shows that the previous configuration is kept.
