---
id: TKT-92KKLHC
type: ticket
title: Live paths for read routes
kind: enhancement
priority: high
effort: m
started: "2026-12-05"
completed: "2026-12-05"
status: done
---

## Description

A server-built UI (FEAT-DRUYKUW) keeps its sidebar badges, dashboards, search
results, sankeys and documents live, but the live subscription paths accept only
entities, lists, views, presence, channels, the inbox and gantts.

Change: these read routes become live paths, replayed as the subscriber through
the same handlers and ACL on the rounds a graph write, lease change or reload
starts: `_nav_status`, `_nav_items`, `_me`, `_flows` (index, tasks, runs, one
run), `_dashboard` and `_dashboard/card`, `_search`, `_sankeys/{name}`,
`_documents/{name}[/{id}]`. Under a UI, the replay chain serves the UI routes
httpapi builds (as `Host.API` does). Shapes that read every row of a type
(dashboards, cards, sankeys, documents, a search with `group_by`) count against
the diagram caps (2 per stream, 4 per identity). Records, comments, piles and
git status need wakes outside the graph and are a separate ticket.

## Acceptance criteria

1. Each route parses with its GET's query keys; other keys and paths are 400.
2. A replay runs as the subscriber: a hidden search match frames nothing.
3. Heavy shapes share the diagram caps.
4. Under a UI the replay serves the UI routes; headless it does not.
