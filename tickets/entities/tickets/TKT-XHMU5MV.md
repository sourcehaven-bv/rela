---
id: TKT-XHMU5MV
type: ticket
title: Make the rendered body diff item-level and link-safe
kind: enhancement
priority: medium
effort: s
started: "2026-12-01"
completed: "2026-12-01"
status: done
---

## Description

The rendered History body diff (TKT-3WJDLGB) shows large diffs for small edits:

- A list or table is one block, so any edit replays the whole list; renumbering an ordered list scrambles every following item.
- Blocks with a link, URL or inline code skip word diffing and show as removed plus added.
- Removed and added blocks pair by position, so an inserted paragraph hides the real edit.
- A ticked task box renders as `[ ][x]`.

## Approach

Diff list items and table rows as units, pair changed units by word similarity,
and word-diff the rendered HTML (tags atomic, keeping the after side's
structure). Formatting-only changes get a dotted underline; moved items get a
marker.
