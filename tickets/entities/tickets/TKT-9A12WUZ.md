---
id: TKT-9A12WUZ
type: ticket
title: Move SPA-only handlers into internal/dataentry
kind: chore
priority: medium
effort: l
started: "2026-11-30"
completed: "2026-11-30"
status: done
---

## Description

Phase 3 of moving the data-entry SPA into its own repository. It follows
TKT-IWE50Q0, which moved the SPA shell into `internal/dataentry` behind the
`WithUI` seam.

The SPA-only API routes move out of `internal/httpapi` so a headless build does
not serve them: `_sidebar`, `_sidepanel/`, `_nav_status`, `_nav_items`,
`_page_status`, `_dashboard`, `_dashboard/card`, `_settings`, `_palette`,
`_theme/logo`, `_theme/export`, `_theme/import`. The URLs and the behaviour in a
full build stay the same. The routes mount on the gated `/api/` mux through the
UI seam, so they keep the JWT gate, the ACL request binding and the visibility
wrappers.

Handlers built only on config and ACL checks move into `internal/dataentry`.
Handlers built on the list pipeline keep their code in httpapi and are handed to
the UI as handlers, because the pipeline is shared with the generic list
endpoint.
