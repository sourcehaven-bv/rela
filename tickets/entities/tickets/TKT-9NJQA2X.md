---
id: TKT-9NJQA2X
type: ticket
title: 'Records aggregate: totals by field'
kind: enhancement
priority: high
effort: s
started: "2026-12-05"
completed: "2026-12-05"
status: done
---

## Description

A grid with `row_field` totals each row by a field of its records (for example
hours per project). The records aggregate folds by owner and time bucket only,
so a client has to read every record. Found while porting data-entry to Halyard
(FEAT-DRUYKUW).

Change: `GET /api/v1/_records/{type}/_aggregate?...&by=<field>` keeps the values
of a single-valued field apart; each point has a `key` (string as is, integer in
decimal, boolean as text), absent for rows without one. A count by a field is a
GROUP BY in SQL (postgres and sqlite through a per-database key expression); a
fold of a numeric field streams rows into the exact decimal folder, as folds
already do.

## Acceptance criteria

1. Points are kept apart per value of `by`; rows without a value form their
own point without a key, distinct from an empty string.
2. The native aggregate equals the generic fold for every by-field kind
(string, integer, boolean, none) on every backend.
3. `by` naming no field, or a list field, is refused.
4. A count by a field runs as one GROUP BY per chunk of owners.
