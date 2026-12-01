---
id: TKT-YW5N8WQ
type: ticket
title: Split data-entry UI config from the API config
kind: chore
priority: medium
effort: l
started: "2026-11-30"
completed: "2026-11-30"
status: done
---

## Description

Follows TKT-9A12WUZ (phase 4 of the data-entry split). Make the SPA own its part
of data-entry.yaml: a config package under internal/dataentry parses the UI-only
keys, and internal/dataentryconfig (the API side) no longer holds their Go
types. One data-entry.yaml, one validation entry point, no wire or
operator-visible change. Verify each key against its real readers; keys with API
readers stay, and the rest of the navigation family is listed as follow-up.
