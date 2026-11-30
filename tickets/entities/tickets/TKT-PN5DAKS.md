---
id: TKT-PN5DAKS
type: ticket
title: Add a Hooks docs page that maps events to rela features
kind: docs
priority: medium
effort: s
started: "2026-11-29"
completed: "2026-11-29"
status: done
---

## Description

rela can already do what backend-as-a-service hook scripts do, but the pieces are spread
over the flows, schema, data-entry, scheduler, mail and webhook guides. Add one
"Hooks" page that answers "how do I run code when X happens": a table that maps
each event to the rela feature, and about eight tested copy-paste recipes. Docs
only; a before-save Lua hook is researched separately and is not documented
here.
