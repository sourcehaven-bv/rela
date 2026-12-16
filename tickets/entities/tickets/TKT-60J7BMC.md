---
id: TKT-60J7BMC
type: ticket
title: 'Configurable entity change log: combine, hide and show field values'
kind: enhancement
priority: medium
effort: l
started: "2026-12-16"
completed: "2026-12-16"
status: done
description: 'Per-type change log config: combine same-user updates, hide properties or system writes, show old and new values.'
---

## Description

The change log on the entity page lists every audited write, including system
writes and bulk updates, so it is noisy. Each entry says only "updated" or names
the changed properties, never their values.

Let the change log be configured per entity type in `app.yaml` under
`entity_views.<type>.change_log`:

- `combine_within`: combine consecutive updates of the entity by the same user and tool within this duration into one entry.
- `hide_properties`: leave these properties out of update entries; drop an update that changed only these.
- `hide_system`: leave out writes by reserved identities (`system:*`, `integration:*`, IdP webhooks).
- `show_values` (default true): show each changed property's old and new value.

All of it runs server-side in `GET /api/v1/_changes`, so every client gets the
same list.

## Acceptance

- A value is served only for a property the reader sees on every row of the type and that survives the same historical redaction as `/_history/{type}/{id}/{v}`. A hidden field's values never appear (ACL test).
- Values come from version snapshots and are shown only when the versions provably bracket the entry; otherwise the property is named without values.
- One page costs a bounded number of store reads (one batch snapshot read for the values).
- rela-deck renders the field list with old and new values.
