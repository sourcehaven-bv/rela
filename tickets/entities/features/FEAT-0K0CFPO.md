---
id: FEAT-0K0CFPO
type: feature
title: Spreadsheet grid editing for records and entities
summary: 'Enter and change many values in a spreadsheet-style grid: hours over records, and bulk edits over a list of entities.'
description: 'A spreadsheet-style grid for entering many values at once: hours over a mutable record type (rows per owner or per field value, columns per day), and later bulk edits over a list of entities (rows per entity, columns per property).'
priority: medium
status: proposed
---

## Description

A spreadsheet-style grid for entering and changing many values at once. Two use
cases:

1. **Hour keeping over records.** Rows are owners or values of a record
field, columns are days, and each cell sums a numeric record field. How hours
are owned depends on the setup: per person with the project as a field, per
timesheet (user and week), or per assignment or project. The grid does not
assume one.
2. **Bulk editing of entities.** Rows are the entities of a list, columns are
properties, and each cell is one property value.

A spike on branch `jv/matrix-editing-mode-1b80fd` built use case 1 (see
TKT-GCDCD17).

## Scope

- Record grid: `grids:` config in `data-entry.yaml`, a `grid:` navigation
kind, a batched read over several owners, keyboard entry and paste.
- Entity grid: a later slice. Build on the editable view tables
(TKT-4Q2EIVZ). Write with `PatchEntity`, never `UpdateEntity`, send a version
check per row, return the per-row affordances batched with the list page, and
use a capped bulk endpoint.

## Later needs for per-user or per-week owners

- A record field type that references an entity. Open question: whether the
id of a project the reader cannot see may show.
- Creating the week's owner on first entry, with a unique (user, week) key.
- Locking a week after approval: a `locked_when:` predicate on the owner.

## Open questions

- Whether days are UTC dates or follow a time zone.
- How a cell that holds several records is edited (today it is read-only).
