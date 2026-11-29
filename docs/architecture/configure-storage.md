# Configure on the SQLite and memory builds

## Problem

The Configure API (`/api/v1/_configure`) edits `schema.yaml`,
`data-entry.yaml`, the `flows.yaml` triggers and writes migration files. Until
now `--config-editing` refused every build except the filesystem build. Two
things blocked the others.

1. A save builds a complete candidate server. The server did this with
   `appbuild.Discover`, which opens the store again. The SQLite build takes an
   exclusive lock on `rela.db.lock`, so the second open failed. The memory
   build would get a new, empty store and lose every record.
2. The editor wrote files through a `storage.RootedFS` over the project
   directory. On SQLite the configuration may live in the `project_files`
   table of the database, where a file write never lands.

## Design

### The candidate reuses the open store

On the SQLite and memory builds, `configureHost.Prepare` no longer discovers
the project. It builds a new `SharedBase` from the serving generation's
`Config`, with the same server options startup used, and assembles it with
`SharedBase.ForReassembly` over the store, searcher and backend handles that
are already open. The MCP schema reload uses the same path (TKT-NU247U).

- No second database open happens, so the lock is not contended.
- The memory build keeps its records.
- The filesystem build is not changed: it still rediscovers the project and
  opens a fresh store and index for each candidate. Build-tagged files in
  `cmd/rela-server` choose the path: `configure_fs.go` for the filesystem
  and Postgres builds, `configure_shared.go` for SQLite and memory, and
  `configure_fs_refusal.go` and `configure_postgres.go` for the refusal.

Ownership follows the MCP reload. The first Services, built by
`appbuild.New`, is the origin. It owns the store and the database handle. On
the shared builds every path that drops a generation calls `CloseAssembly`:
retiring the old generation, discarding a candidate, and the error paths of
Prepare. `CloseAssembly` stops that generation's background workers and
leaves the store open. Nothing closes the shared store while the process
serves. rela-server does not close its services at exit today, on any
build, so the process exit releases the database lock as before.

`ForReassembly` used to carry only part of the database recipe's handles. The
SQLite recipe also supplies the migration record, state store, comment store,
channel store and flow-run store from the database. Each assembled
`Services` now keeps the recipe's `backendOverrides`, `ForReassembly` copies
them onto the new base, and `Assemble` passes them on. Without this, a reloaded SQLite server would
read its migration record from a file beside the database and replay every
migration. This also fixes the same gap in the MCP reload.

### Config files behind one interface

`appbuild.ConfigFilesFor(svc)` returns the project's editable
configuration as an `appbuild.ConfigFiles`. The handlers do not branch on the
backend.

- Filesystem and memory builds: a `RootedFS` over the project directory, as
  before. The memory build keeps its configuration on disk.
- SQLite build: a layered value over the project directory and the
  `project_files` table. A read resolves disk first, then the table, the
  same order the server loads configuration in. A write lands where the read
  resolved: a file present on disk is replaced on disk, otherwise the row in
  the table is replaced. A new file, such as a migration file, goes to the
  table, because the database is the canonical copy on this build. This rule
  stops a database write from being hidden behind a file on disk. The disk is
  checked again just before each write. A remove deletes the row, with the
  new `configsql.Loader.Delete`, or the file when it is on disk. The restore
  after a failed save uses the same calls, so a new file the save put in the
  table is deleted from it again. The layered type is unit tested; a failed
  save after a table write is not tested end to end.

Each write is atomic on its own: a disk write renames a temporary file, and a
table write is a single `INSERT ... ON CONFLICT` statement. A save writes
several files one after the other, exactly as on the filesystem build. The
existing compare, write and restore logic in `configedit` therefore applies
unchanged, including the conflict check on each file just before it is
written. That check is compare then write, not a compare and swap: an
operator who edits a file in the same instant can still be overwritten. This
window exists on the filesystem build today, and the save mutex closes it for
saves made through the API.

### What stays the same

- Validation, the preview, the dry run, migration steps and their counts, and
  the ETag and conflict rules live in `configedit` and are not changed.
- The `config:edit` gate and the checks in `validateConfigEditing` (acl.yaml
  required, a verified identity beyond loopback, not with `--read-only`) are
  unchanged.
- A save pauses the serving generation, writes, prepares the candidate,
  migrates, then activates it and sends the `config-changed` live event, as
  before.

### Postgres stays refused

Postgres runs as several nodes over one database. A save on one node would
change the shared data and configuration, while the other nodes keep serving
the old schema with no signal to reload and no fence around the migration.
Supporting it needs a cross-node reload and migration fence. That is a separate
design. `--config-editing` keeps refusing the Postgres build, and the error
now says why.

## Threat model

Assets: the project configuration, the records a migration rewrites, and the
audit trail.

| Threat | Mitigation |
| --- | --- |
| A caller without `config:edit` changes the schema. | The ACL gate is unchanged. Every Configure route requires `config:edit` from a verified identity; `--config-editing` still refuses to start without acl.yaml or an identity source. |
| A caller writes a file outside the editable set, or a path that escapes the project, for example `../x`. | `configedit` only writes its fixed file names and `migrations/<generated>.yaml`. The disk layer is a `RootedFS`, which rejects traversal in the name. It does not resolve symlinks: a symlink inside the project that points outside it is followed. That needs write access to the project directory, which is outside this model. The table layer validates each name with the same rules `configsql` applies to `rela db load`. |
| A database write is hidden by a file on disk, so the editor reports success but the server keeps the old configuration. | A write lands where the read resolved, and the disk is checked again just before each table write. A file created on disk between that check and the write can still shadow it; that needs shell access to the project directory, which already allows any change. |
| Two saves, or a save and an operator edit, interleave and one is lost. | The save mutex serializes saves in the process. Each file is compared with the bytes read just before it is replaced; a difference is a conflict (409). |
| A half-written save is served. | The serving generation is paused during the save. A failed candidate build restores the files written, newest first. |
| The candidate and the old generation both write to the shared store. | Request writes to records are frozen while the save runs. Background workers are not: the candidate's assembly starts its own sweeps and job queue in Prepare while the old generation's still run, until retirement calls `CloseAssembly`. This is the same overlap the filesystem build has today, where both generations write the same files. The scheduler is handed over, so a scheduled task never runs twice at once. |
| A migration fails part way and cannot be undone. | Unchanged from the filesystem build: a migration that has not started restores the files; one that has started reports the error and leaves the record so `rela migrate status` can show it. |
| A reload reads runtime state from the wrong place and replays migrations. | Re-assembly carries every database handle of the predecessor (see above). A test checks the migration record survives a save. |
| Several Postgres nodes diverge. | Postgres stays refused. |

## Tests

Go tests in `cmd/rela-server` run on the SQLite and memory builds. They cover
a read, a save, a conflict, a save with a migration and the reload that
follows it, a refused save that leaves the store writable, and the
`config:edit` gate on read and save. The write freeze during a save lives
in `serve.go`, shared by every build, and is tested by
`TestPause_HoldsRecordWrites` on the filesystem build. Unit tests in `internal/appbuild` cover the layered files on
SQLite.
