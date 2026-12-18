---
id: TKT-WA83CC6
type: ticket
title: Rename the old config file inside a project database
kind: enhancement
priority: high
effort: s
started: "2026-12-16"
completed: "2026-12-16"
status: done
---

## Description

TKT-DWE6MJO renamed the project config file `data-entry.yaml` to `app.yaml`.
rela refuses a project that has only the old name and tells the user to rename
the file. A desktop document keeps its config in its database, in the
`project_files` table, and a document set up by an older desktop stores it as
`data-entry.yaml`. Its user cannot rename a file, so the document no longer
opens. The same holds for a folder project whose `.rela/rela.db` carries the old
name from an earlier config import.

Add `localbackend.RenameOldConfig(ctx, path)`. It renames the stored
`data-entry.yaml` to `app.yaml` in the database of the closed project opened
from `path`, in one statement. When `app.yaml` is already stored it changes
nothing: the stored `app.yaml` is read and the old row is left alone. The
desktop calls it after the user agrees.

## Threat model

- Input: `path` comes from the desktop, which has the user's open dialog,
recent list or Finder behind it. The function opens only the project database
found from that path, as the other database actions do.
- The names are fixed: only the pairs that rela itself renamed
(`rootfs.RenamedFrom`). A caller cannot rename any other stored file.
- The rename is one statement. It never replaces a stored `app.yaml` and
leaves the database unchanged on any error.
- The project's exclusive lock refuses a database that is open elsewhere.
- No content is read, written or logged; only the row's path changes.
