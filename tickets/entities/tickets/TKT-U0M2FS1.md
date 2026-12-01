---
id: TKT-U0M2FS1
type: ticket
title: 'Rows: stable row keys and row-level patch operations'
kind: enhancement
priority: medium
effort: l
started: "2026-11-30"
completed: "2026-11-30"
status: done
---

## Description

Use the reserved key field for stable row identity, and add patch operations
that insert, update or remove one row, so concurrent edits of different rows do
not overwrite each other.

Follow-up to TKT-0VGEGH3 (FEAT-PULEF9Y, research RES-M4RSM7A).

## Design

**Row keys.** Every row may carry the reserved `key` cell: a string of 1 to 64
characters from `[A-Za-z0-9_-]`, unique within the value. A bad or duplicate key
is a hard `invalid_rows` error. `key` is never declared in `rows.fields`, so it
is not a cell for roll-ups, filters or the form grid. The manager gives every
keyless row a fresh random key (`r` + 10 base32 characters) when a write changes
the rows value. An unchanged stored value is left alone, so the downgrade in
`rowsShapeAsWarning` still holds and legacy data is keyed on its next edit, not
by a migration. The form widget already spreads each row, so it sends keys back
on save.

**Row ops on `entity.Patch`.** `Patch.Rows map[string][]RowOp` names a rows
property and the ops to apply to its stored value, in order:

- `insert`: add `Values` as a new row, before the row with key `Before`, or
at the end when `Before` is empty. `Key` is optional; a given key must be free.
- `update`: merge `Values` into the row with `Key`. A nil value removes the
cell. Cells not named are kept.
- `remove`: drop the row with `Key`.

`patchEntityOnce` resolves the ops against the raw stored row, before the field
gate, and turns them into an ordinary `Properties[prop]` upsert of the whole new
value. So the field gate, computed check, `WriteRecheck`, validation (including
`max`) and audit see a normal property write, and no new authorization path
exists. A patch that names a property in both `Properties`/`MetaUnset` and
`Rows`, names a property that is not of type rows, or an op on a missing key,
fails with `ErrRowOp` (HTTP 422 `invalid_row_op`). A missing key is a
conflict-shaped error a client can re-read on.

**Concurrency.** `PatchEntity` already writes a compare-and-swap against the
version of its merge base and retries on a conflict (pgstore: version check
inside the write transaction). Because ops are re-applied to each retry's fresh
read, two writers editing different rows both land. Two updates of the same row
merge cell by cell, last writer wins per cell. An update racing a remove fails
with `ErrRowOp` instead of resurrecting the row. A caller that wants "nothing
changed since I read" still sets `ExpectedVersion`.

**Review fixes.** `key` inside an op's `Values` is refused (`ErrRowOp`); the
op's `Key` is the only way to name it. Keys are assigned on create as well as
update. Code that iterates row cells (filter match, roll-ups, sort, sync merge)
skips `key`.

**HTTP.** `PATCH /api/v1/{plural}/{id}` accepts `"rows": {"lines": [ops]}`. A
request whose only entity change is `rows` does not pin the patch to the read
version, so concurrent row edits from two browsers do not 412; a request with
`If-Match` or `preconditions` keeps its precondition. Lua, MCP and CLI exposure
is a follow-up.

## Threat model

- **Field-level ACL bypass.** Ops become a `Properties` upsert before
`checkFieldWrite` and `WriteRecheck`, so a caller who may not write the property
is refused exactly as for a whole-value write. Test pins it.
- **Hidden values.** The merge base is the raw stored row (write-prep read,
as for every patch). The response is served through the visibility wrappers, so
redacted cells are not echoed. A caller who cannot read the property cannot
write it either (`visible:` implies the write gate), so ops cannot be used to
probe hidden rows; `ErrRowOp` for a missing key is only reachable on a property
the caller may write.
- **Existence oracle.** Ops resolve after the read gate and the row ACL, so
a hidden entity still gets the uniform 404 before any row-op error.
- **Resource use.** Ops per request are capped at `RowsMaxLimit`*2; the
result is still bounded by `max`, and the PATCH body is capped at 8 MiB (`maxPatchBodyBytes`).
- **Key injection.** Keys are restricted to `[A-Za-z0-9_-]{1,64}`, so a key
cannot carry markup or path characters into exports or the UI.
- **Lost updates.** Covered by the CAS retry above, and on postgres by the
version check in the write transaction.

## Test plan

- metamodel: key validation (format, duplicate, reserved still refused as a
declared field).
- entitymanager: insert/update/remove/before, errors, key assignment on
change only, field gate refusal, concurrent different-row patches both land
(memstore + race-named test), postgres via storetest-backed run if available.
- dataentry: PATCH with `rows` ops, 422 on bad op.
