---
id: TKT-GCDCD17
type: ticket
title: Week grid for hour entry over records
kind: enhancement
priority: medium
effort: l
started: "2026-11-30"
completed: "2026-11-30"
status: done
---

## Description

Add a week grid for entering hours (or any numeric value) over a mutable record
type. Feature: FEAT-0K0CFPO. A spike built and tried it first; this ticket
finished it, with `examples/record-grid` as the demo.

Config, in `data-entry.yaml`:

```yaml
grids:
  my_week:
    records: hours       # a record type with mutable: true
    value: hours         # an integer or decimal field; each cell sums it
    owners: people       # a list of the record type's owner entities
    row_field: project   # optional; set: one owner at a time, a row per value
navigation:
  - grid: my_week
```

The grid shows one week with row and day totals. Typing in a cell appends,
updates or deletes the one record behind it. A cell with several records is
read-only. Enter, Tab and the arrow keys move; a pasted block fills cells.

## What was built

- `GET /_records/{type}/_batch?owner=…&from=…&to=…`: up to 100 owners and
5000 rows, with a `truncated` flag. Owners the reader cannot see are skipped and
look the same as missing ones (`internal/records/ownerslist.go`). The store
reads an owner set in one statement per page (`records.ListQuery.Owners`).
- `grids:` config with load-time checks, and a `grid:` navigation kind.
- `GridView.vue` and the pure helpers in `utils/recordGrid.ts`.

## Findings from the spike

1. Enter followed by the blur saved a cell twice. The spike saves each cell
one write at a time. Pin this with a test.
2. A stale revision (409) is detected and the typed value kept. Add a way to
see the other value or reload the cell.
3. Records have no live-update events, so other tabs see changes only after
a reload.
4. `_rows` reads the store once per owner. Add an owner list to the record
list query in every backend, and pin the cost with a budget test.
5. Days are UTC dates. Decide whether they follow a time zone.
6. A new navigation kind touched about ten files.

## Acceptance criteria

- [x] A threat model and a design review before the build.
- [x] `_batch` is one store query per page on every backend, with a budget
test, and the hidden-owner case is pinned in the storetest suite.
- [x] Saves to one cell never overlap; a test types and blurs quickly.
- [x] A conflicting cell can show the other value.
- [x] Docs for `grids:` in the data-entry config reference.
- [x] An e2e test enters, edits, clears and pastes hours.
