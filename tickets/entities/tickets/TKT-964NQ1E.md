---
id: TKT-964NQ1E
type: ticket
title: 'Remote sync: merge rows properties by row key'
kind: enhancement
priority: low
status: backlog
---

## Description

`internal/remotesync` refuses a `type: rows` field (TKT-V3ZZ8T9). Its ledger
keeps one digest per field, not the base value, so a per-row three-way merge
needs a digest per row key in the ledger base, and the push, gone, delete and
held-conflict paths must read it. Reuse the per-key rules of
`syncmerge.mergeRows`.
