---
id: TKT-V3ZZ8T9
type: ticket
title: 'Sync merge: merge rows properties by row key'
kind: enhancement
priority: medium
effort: m
started: "2026-12-05"
completed: "2026-12-05"
status: done
---

## Description

`rela.sync.merge` (internal/syncmerge) refuses a `type: rows` property. Merge it
by row key (TKT-U0M2FS1): a row changed on one side merges; a row changed on
both sides, or changed on one and removed on the other, is a conflict reported
per row. Each side keeps its own version of a conflicted row, so no edit is
lost. Rows without valid unique keys fall back to a whole-value three-way
compare. remotesync keeps refusing rows; per-row digest bases there are a
follow-up.
