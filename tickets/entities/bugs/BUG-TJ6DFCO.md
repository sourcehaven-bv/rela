---
id: BUG-TJ6DFCO
type: bug
title: rela.get_version returns nil for versions written before a type rename
description: After a rename_entity_type migration, rela.get_version returns nil for every version written under the old type name, and a missing version cannot be told apart from an unreadable one.
priority: high
effort: m
why1: visibility.snapshotEntity refused every version whose type differed from the live row's type and answered store.ErrNotFound.
why2: The check guards against a cross-type leak (RR-2S0ZP8), and it could not tell a type that still has its own ACL from a name a migration renamed away.
why3: The readers had no view of the current schema, so they could not ask whether the old type still exists.
why4: Type-rename migrations and content versioning were built separately; no test read history across a rename.
why5: Errors from the history path were collapsed into one not-found answer, so a script could not tell an absent version from a refused one and the defect looked like missing data.
prevention: An end-to-end sqlite test now runs a rename_entity_type migration and reads the whole history from a scheduled script. A served version reports current_schema, and an unreadable version raises version_unreadable instead of answering nil.
started: "2026-12-07"
completed: "2026-12-07"
status: done
---

## Symptom

A data migration that renames an entity type (`rename_entity_type: {from: task,
to: ops.task}`) leaves the earlier versions of each entity under the old type
name. After the rename, `rela.get_version(id, n)` returns nil for every
pre-rename version. A script that reads the history to derive dates cannot tell
"this version does not exist" from "this version cannot be served", so a strict
script fails and a lenient one silently computes wrong values.

The same happens after a migration that removes a type and moves its rows
elsewhere.

## Root cause

`visibility.snapshotEntity` refuses any snapshot whose type differs from the
live row's type and answers `store.ErrNotFound`. The check guards against a
cross-type leak: the row gate ran for the live type, so a version of another
type with its own ACL must not be served under it. A renamed-away type has no
ACL of its own any more, but the check cannot tell it apart.

## Fix

1. `visibility.snapshotEntity` serves a version of another type than the live row only when all
of these hold: the face matches; the current schema no longer declares that type
(renamed away or removed); every later version up to the type change is an
update and the type change itself is an update, which is how the sweep records a
migration's in-place rename (a conversion records a rename row, so it stays
refused); and no create, delete or purge follows the version, because the
store's lineage does not stop at a delete and an earlier entity may have had the
same id. A type that is still declared stays refused.
2. Such a version keeps the type it was written with. It is redacted as the live type under the
historical-subject marker, and the properties the live type does not declare are
dropped, because the live type's `visible:` grants cannot judge them.
3. The readers get the schema through `WithHistory`, from the same metamodel the rest of the
wiring uses. Without it they refuse every cross-type version, as before.
4. `rela.get_version` / `rela.version_by_tag` tables carry `schema` (the version's schema hash)
and `current_schema` (true when it equals the current render-schema hash).
5. Distinct answers: nil means the entity is missing or hidden, or the version number does not
exist. A version that exists but cannot be served (a purge row, another declared
type or face, or an earlier lifecycle) raises `<binding>: version_unreadable:
...`.
6. The HTTP history API is unchanged: it keeps its own same-type check, and restore stays
same-type.

Not done: `rela.type_lineage`. It needs the migration files at runtime, which a
database-backed server does not always have.

## Threat model

- Cross-type leak (RR-2S0ZP8 class): a caller who may read the live type reads content written
under another type's stricter ACL. Mitigated: only types the current schema no
longer declares are served; a declared type keeps the refusal. A name
re-declared later is refused again.
- Reused id: a deleted entity of a removed type, whose id a readable entity later takes, also
when a purge removed the delete row. Mitigated: any create, delete or purge
after the version refuses it. Pinned by tests.
- Conversion then type removal: content converted away from a restricted type. Mitigated: a
conversion records a rename row, which refuses the version.
- Residual, by design: a rename migration into a type with looser read grants exposes the
earlier versions to that type's readers, because history is read with today's
ACL (DEC-TDEF3GD).
- Field leak: the snapshot is redacted with the live type's `visible:` grants under the
historical closed world, and properties the live type does not declare are
dropped.
- Existence oracle: unchanged. A hidden entity is still nil, like a missing one. The new
`version_unreadable` error only distinguishes versions of a readable entity
whose op and type `rela.history` already lists for the same caller.

## Follow-up

The ACL guide now says that an id rename passes only after the type change (GitHub issue 295).
