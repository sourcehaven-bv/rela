---
id: TKT-FSL55E3
type: ticket
title: Document before-save hooks
kind: docs
priority: medium
effort: s
started: "2026-11-30"
completed: "2026-11-30"
status: done
---

## Description

Document before-save hooks (RES-CMIRNKV). It depends on the entitymanager
integration ticket.

- `docs/flows.md`:
  - a `hooks:` section;
  - the evaluation order;
  - the paths that skip the hook (cascade writes, copy, conversion, restore) and why.
- `docs/lua-scripting.md`:
  - the hook mode;
  - which functions are removed, and the RE2 helpers that replace them;
  - the caps and the 20 ms deadline;
  - the string-form inputs, and nil meaning unset.
- Security notes:
  - a hook may copy a field hidden from the caller into a visible one, and a refusal message may quote a value, so both are operator disclosure decisions;
  - memory is bounded only by the deadline.
- Add recipes to the hooks recipes page: normalise an e-mail address, build a slug, refuse with a message.
- Add a changelog entry.
