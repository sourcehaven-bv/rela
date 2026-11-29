---
id: TKT-U0M2FS1
type: ticket
title: 'Rows: stable row keys and row-level patch operations'
kind: enhancement
priority: medium
effort: l
status: backlog
---

## Description

Use the reserved key field for stable row identity\, and add patch operations
that insert\, update or remove one row\, so concurrent edits of different rows
do not overwrite each other.

Follow-up to TKT-0VGEGH3 (FEAT-PULEF9Y, research RES-M4RSM7A).
