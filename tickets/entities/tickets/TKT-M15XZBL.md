---
id: TKT-M15XZBL
type: ticket
title: 'Lua rela.detach_file: remove a file from a file property'
kind: enhancement
priority: medium
effort: s
started: "2026-12-12"
completed: "2026-12-12"
status: done
---

## Description

A Lua binding that removes one file from a `file` property of one face:

```lua
local removed, err = rela.detach_file{
  entity = "DOC-1@draft", property = "signed", filename = "signed.pdf",
}
-- removed = the name removed, or "" when the face held no such file
```

`filename` may be omitted when the property holds exactly one file. Since the
attachment hardening, `rela.update_entity` cannot clear a file property, and Lua
had no way to remove an attachment.

## Approach

Mirror `rela.attach_file`: a consumer-side interface in `internal/lua`, the
implementation in `httpapi` (`bindScriptRequestState`, `scriptWriteTarget`, then
`attachment.Service.DetachFile`), and an `appbuild` holder so schedules, flow
steps and background automations get it too. Refuses inside a store transaction.

ACL and audit match the HTTP DELETE route: row read gate, hidden property,
locked entity, `update` on the face (denial audited), field-write affordance.
The face value change is an entitymanager write, so it is audited and runs `on:
update` automations. Bytes go only when no other face references the storage
key, so another face that shares the file keeps it.
