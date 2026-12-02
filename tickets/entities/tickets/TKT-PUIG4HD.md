---
id: TKT-PUIG4HD
type: ticket
title: Detail view as a tab of an entity page
kind: enhancement
priority: medium
effort: m
started: "2026-12-02"
completed: "2026-12-02"
status: done
---

## Description

An entity's detail screen (`/entity/<type>/<id>`) cannot host tabs. An entity
page (`pages:` with `entity_type:`) hosts tabs scoped to one entity, but cannot
show the type's detail view. A user who reviews clusters wants the detail view
(inline inputs, tables) and a kanban of the cluster's comments on one screen.

## Design

Option (a), extended entity pages:

- A tab of an entity page takes `detail: true` with `scope: root`. It renders the anchor with the type's detail view, the same `EntityDetail` the detail screen mounts, reading the same `/views` endpoint.
- An entity page with a detail tab is the type's detail page. The SPA's entity route redirects (replace) `/entity/<type>/<id>` to `/p/<page>/<id>/<detail-tab>` when the sidebar payload serves that page and tab to the principal. Every detail link, search hit and panel "open" therefore lands on the page.
- At most one page per entity type may have a detail tab, and a page at most one. Otherwise the config fails to load.

Rejected, option (b), `tabs:` on a `views:` entry: it duplicates the page tab
model (scope, permission, links, steps) inside views, and gives two ways to
configure the same screen.

## Threat model

- No new read path. The detail tab reads through the existing `/views` endpoint with its row gate and field redaction. The kanban tab uses the existing page scope.
- The redirect is decided from config served in the sidebar payload, with no entity lookup, so it is no existence oracle. A hidden or missing entity gets the page's uniform not-found, as on the entity route.
- A tab `permission:` stays a UX filter. Without the tab, no redirect happens and the entity route works as before.
- Config is not secret (AGENTS.md), so serving which page is a type's detail page discloses nothing.
