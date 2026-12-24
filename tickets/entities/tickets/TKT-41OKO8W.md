---
id: TKT-41OKO8W
type: ticket
title: Split App into a request guard and an entity help handler
kind: refactor
priority: medium
effort: s
completed: "2026-12-24"
status: done
---

## Description

`httpapi.App` carried two plimsoll directives (42 methods, 22 exported). Part of
TKT-N0IKN9.

- `requestGuard` holds the Host and Origin allowlists, the principal resolver,
the principal header and the JWT gate, with their setters. `App` embeds it.
- `entityHelpHandler` serves `/api/help/`.

Routes, middleware order and status codes are unchanged and the directives are
gone.
