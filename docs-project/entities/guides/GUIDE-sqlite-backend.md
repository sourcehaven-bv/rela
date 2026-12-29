---
audience: intermediate
id: GUIDE-sqlite-backend
order: 14
status: published
summary: Run rela against an embedded SQLite database — one file, no server, single process
title: SQLite Backend
type: guide
---

By default rela stores entities and relations as markdown files. The
**SQLite build** stores the same data — entities, relations and
attachments — in a single embedded database file instead, with no database
server to run. It is selected at compile time with the `sqlite` Go build tag
and shipped as `rela-sqlite` and `rela-server-sqlite`.

It sits between the other two backends. The filesystem build keeps everything
in git-diffable markdown but holds the whole graph in memory and rebuilds its
search index at startup. The PostgreSQL build gives you indexed queries and
multi-process deployment, at the cost of running a database. SQLite gives you
the indexed queries without the server — for **one process at a time**.

Use it for a desktop install or a single-server deployment. If you need two
processes against one dataset, use PostgreSQL; this backend will refuse to
start rather than let that happen.

## Server with and without the web UI

`rela-server-sqlite` serves the API without the web UI.
`rela-deck-sqlite` is the same server with the web UI. It is built from the
[rela-deck](https://github.com/sourcehaven-bv/rela-deck) repository. Both take
the same flags. `rela-server-sqlite` serves the REST API under `/api/v1`,
server-sent events and the remote MCP endpoint, and nothing else:

- `/` answers a short text that points to `/api/v1` and to the OpenAPI
  document.
- `/static/` and every other web UI path answer 404.
- Custom apps no longer get the built-in editor, so `_rela-editor.js` and
  `_rela-editor.css` answer 404.
- Co-editing is off, and operator assets under `/_custom/` are not served.

Use it when clients reach rela only through the API or MCP, or when you host
a UI elsewhere. To build it from source, run `just build-server-sqlite`.

Releases before rela-server became API-only shipped this server as
`rela-server-headless-sqlite`, in the archive
`rela-headless-sqlite_<version>_<os>_<arch>`. That archive ships for one
more release, with the same binary as `rela-server-sqlite`, and is then
removed.

## What still lives on disk

SQLite stores the data. By default the project's schema and configuration are
read from the filesystem exactly as in every other build:

- `schema.yaml` — the entity/relation schema.
- `templates/`, `scripts/`, `acl.yaml`, `app.yaml` and the rest —
  operator-authored configuration.
- `.rela/` — the per-machine cache, the audit log, and the database itself.

So a SQLite deployment still points at a project directory. The database is
created at `.rela/rela.db` the first time you open the project; there is no
connection string to configure.

The database can also **carry the configuration**, so that `rela.db` alone is
a working project:

```bash
rela db load              # store the config files in rela.db
rela db dump ./config     # write the stored config files back out
```

`rela db load` replaces the stored set: a file you removed from the directory
is removed from the database too. Files on disk always take precedence over the
stored copy. A project that has both is a project being edited, so rela reads
the file you just wrote, and falls back to the stored copy only for files that
are not on disk.

Only config files are stored: the schema and its includes, the root config
files (`app.yaml`, `acl.yaml`, `schedules.yaml`, ...) and the files
under `scripts/`, `actions/`, `validations/`, `migrations/`, `templates/`,
`custom/` and `apps/`, and the `.lua` modules under `lib/`. Hidden files are never stored, so `.rela/secrets.yaml`
stays on the machine. `rela db load` refuses a symlink anywhere in that set,
and `rela db dump` refuses to write any other name.

A `rela.db` that carries config carries code: Lua scripts, external
`transforms:` commands, and `custom.js`, which runs inside the app. Trust one
the way you trust a project repository you clone. When a database comes from
someone else, `rela db dump` it and read the config before you open it.

## Back up and restore

Use the SQLite build with two explicit file paths. Create the destination
directories first on a trusted local filesystem that supports hard links.

```bash
rela-sqlite db backup .rela/rela.db /safe/snapshot.db
rela-sqlite db restore /safe/snapshot.db /recovery/.rela/rela.db
```

Backup uses SQLite's online backup API to include committed changes in the
write-ahead log. Both commands check the standalone copy with SQLite's integrity
check, the schema version and core columns before creating a new file. They
refuse to overwrite a file and do not migrate the database.

Use trusted sources only. A copy includes embedded configuration and data for
all users. Protect it like the original. Back up files outside the database
separately, including local configuration and secrets. Restore into a fresh
project directory, supply those files and check representative rows and
attachments before switching over. Keep the original until then.

## Single process, enforced

Opening the project takes an exclusive lock. A second process gets a clear
refusal naming the process that holds it:

```text
sqlitestore: another process is using /path/.rela/rela.db; this backend is
single-process by design. Stop the other process, or use the PostgreSQL
build for a multi-process deployment
```

This is a refusal rather than a warning for a specific reason. rela enforces
`unique: true` properties with a scan-then-write check that is not wrapped in a
transaction. With one writer that window is narrow and harmless. With two
processes there is **no backstop at all** — both can pass the check and both
can write, and nothing reports it. The PostgreSQL build closes that with a
database-level unique index; this build closes it by ensuring there is only
ever one writer.

The lock is released when the process exits, including on a crash: it is an
OS-level advisory lock on a sidecar file, not a flag written into the database.

## Not supported on network or sync filesystems

Do not put a SQLite-backed project on iCloud Drive, Dropbox, OneDrive, or an
SMB/NFS share. SQLite's write-ahead log needs shared memory that those
filesystems do not provide, and the file locking they report cannot be trusted.

rela checks this at startup and **refuses to open** rather than corrupting the
database later:

```text
sqlitestore: WAL could not be enabled (journal_mode="delete") for
/path/.rela/rela.db — this usually means the file is on a network or
file-sync filesystem (iCloud, Dropbox, SMB), where SQLite is not safe
```

Keep the project on local storage. If you want it on more than one machine,
that is what the PostgreSQL build is for.

## What you give up

Compared with the **filesystem** build:

- **No markdown files.** Entities live in the database, so you cannot `grep`
  them, hand-edit them, or review a change as a diff.
- **No git history.** The filesystem build gets version history for free
  because every entity is a file in your repository. The SQLite build replaces
  that with built-in content versioning, the same way the PostgreSQL build
  does — a time machine you can list, diff and restore from, stored in the
  database rather than in your repository. What you give up is the _review_
  workflow: history is queryable, but there is no pull request to read.

Compared with the **PostgreSQL** build:

- **One process.** No shared server, no multi-tenant deployment.
- **No cross-process change feed**, because there is no second process.
- **No shared runtime state.** Settings, the render cache and the operator's
  logo live under `.rela/` rather than in the database. That is deliberate:
  node-local state is only a problem when several processes serve one project,
  and this backend is single-process by construction.

Content versioning, version purge and comments are NOT in that list any more —
both backends implement the same contract, and one shared conformance suite
holds them to it.

Comments are the one thing that went into the database _despite_ the
single-process argument above, and the difference is worth naming. Settings and
a render cache are about the machine; a comment is about the content. An
operator who copies `rela.db` expecting "the project" would otherwise find every
entity present and every remark on them left behind.

## What you get

- **Fast startup on large projects.** The filesystem build parses and indexes
  every markdown file before it can serve a request; SQLite opens the file and
  reads what it needs. On a 10,000-entity project the difference is
  milliseconds versus seconds.
- **Real transactions.** A failed write is rolled back completely, and nothing
  observes a change that did not commit — the same guarantee the PostgreSQL
  build makes, which the filesystem build cannot.
- **Numbers that do not return.** The database remembers the last number of each
  [sequence property](schema.md#sequence-properties), also after its entity is
  deleted.
- **One file to back up.** Copy `.rela/rela.db` while rela is not running.
- **Search inside the database.** Full-text search uses SQLite's FTS5, in
  `rela.db` itself, so there is no index folder to build at startup. It
  matches any part of a word, ignoring case, as the PostgreSQL build does: a
  search for `port` finds "report". Older versions of this build kept a
  separate search index; the first start after upgrading builds the new one
  from the data.
- **Queries answered in the database.** Lists, counts, query scopes and the
  ACL's relation gates run as one SQL statement each, as on PostgreSQL, and
  listings never load markdown bodies they will not show. The
  build also derives the same indexes from your static queries and lists. It
  creates `rela_derived_query__…` and `rela_derived_list__…` indexes at
  startup, so a list page sorted ascending reads one index range instead of
  sorting the whole type. A descending sort still sorts its last key. The
  PostgreSQL guide's "Derived schema" section describes which queries qualify;
  the rules are the same here.

## Derived indexes

Startup converges the derived indexes on what `app.yaml` declares:
missing ones are created, undeclared ones are dropped. A missing
`app.yaml` is valid. An invalid or unreadable one skips the reconcile
and keeps the existing indexes, because dropping them on a half-read file would
be worse than leaving them stale.

```bash
rela db reconcile           # create/drop derived indexes to match the configuration
rela db reconcile --dry-run # show what WOULD change; non-zero exit if anything would
```

`rela db reconcile` opens the database, so it cannot run while a server has the
project open. A dry run changes nothing: with no database yet it says so and
exits 0, and it refuses a database whose schema is older than the binary
instead of migrating it. `unique: true` does not produce an index on this
build: the single-writer lock above is what makes the application-level check
sound.

## Undoable deletes

A web-app delete can be undone for a short while (see the data entry guide).
While it waits, the deleted rows sit in `marked_entities` and
`marked_relations` inside `rela.db`, so they survive a restart like the rest
of the data.

## Moving a filesystem project to SQLite

A markdown project, one with files under `entities/` or `relations/` and no
`.rela/rela.db`, opens on its markdown files in the SQLite build too, exactly
as the filesystem build opens it. It moves to the database when you import its
data with `--data`; from then on the database is what opens. Commands that only
read the database (`rela db dump`) refuse a project that has none, and
`rela db load` without `--data` refuses a markdown project, because creating
its database would leave it empty.

**From markdown to SQLite.** Run this in the project directory with the SQLite
build:

```bash
rela db load --data
```

It imports every entity, relation, attachment and comment thread, the runtime
state under `.rela/` and the applied-migration record, then stores the
configuration as above. IDs, properties, bodies and relation properties are
kept. Timestamps are not: each row gets the time of the import. The import
writes the rows as they are, without running triggers or validation, and
records one `fs-import` entry in the audit log. Every row is attributed to the
`fs-import` tool.

The import refuses a database that already holds entities. `--force` imports
anyway, but an ID that is already stored still stops it, and a setting or
migration record the database already holds is kept and listed. The import is
one transaction, so a failed import writes nothing and you can run it again.
It runs the same checks as `db import-fs` below and prints the same list of
problems and of files it did not copy. Use
`--from <dir>` to read the configuration and data from another directory.

Once the import has succeeded, the `entities/`, `relations/` and `attachments/`
directories are no longer read. Keep them as a backup or remove them.

**From SQLite to markdown.** Write the configuration and the data into a new
directory:

```bash
rela db dump --data ./exported
```

The result is a markdown project the filesystem build opens. The command
refuses a directory that already has `entities/`, `relations/`,
`attachments/` or `records/`, with or without `--force`; `--force` only allows overwriting
config files. The markdown is written in rela's own format, so it can differ in
layout from hand-written files while holding the same content.

Both commands open the database, so they fail while a server or the desktop app
has the project open. Content history, comments and the migration record stay
in `rela.db`; they are not part of the markdown export.

**Into a new directory.** `rela-sqlite db import-fs` copies a filesystem project into a new project
directory whose data lives in `.rela/rela.db`:

```bash
rela-sqlite db import-fs ./my-project ./my-project-sqlite
```

The source is only read; it is unchanged afterwards. The target must not
exist yet. The command builds the new project in a hidden directory beside
it and renames it into place only when every row is written, so a failed run
leaves nothing behind. If the process is killed, a hidden
`.<target>.import-<random>` directory may remain beside the target; delete it.

What is copied:

- Every entity and every face, relation, attachment and comment thread.
- The runtime state under `.rela/` (user defaults, logo and theme, CalDAV
  aliases, scheduler run times) and the applied-migration record.
- The project files (`schema.yaml`, `app.yaml`, `templates/`,
  `scripts/` and so on), `.rela/config.yaml`, `mail.yaml`, `ai.yaml`,
  `secrets.yaml` and the audit log.

What is not copied:

- **Git history.** Version history in the new project starts at the import.
- **Deletes waiting for undo.** The entity, its relations and its attachments
  stay behind.
- **Files the filesystem store does not read**, such as a folder for a type
  the schema does not declare. The command lists each one with the reason.
- **Caches**: the search index and the rendered-document cache rebuild
  themselves.

Both commands refuse to write anything when they find a problem: an id used in
two type folders, two ids that differ only in case (the database treats them as
one), a relation file whose frontmatter disagrees with its file name, a value
the database cannot store, or a file still encrypted by git-crypt. They report
every problem found in one run, so you can fix them all and run it again.

Dates and times written without quotes in YAML are stored as text in their
standard form (`2026-03-04`, or RFC 3339 for a datetime), which is how the
database builds store them anyway.

After the import:

- Open the new directory with `rela-sqlite` or `rela-server-sqlite`.
- Run `rela-sqlite analyze` there. The import copies rows as they are; an
  entity that fails a schema validation is copied, not refused, and `analyze`
  lists it the same way it did in the source.
- If you deliver secrets as a systemd credential, run
  `rela secrets credential-name` in the new directory: the name depends on the
  project path.
- The new directory is not a git repository. `.rela/` is in its `.gitignore`,
  so the database is never committed if you make it one.
- If the source used git-crypt, the database stores that content
  **unencrypted**. Protect the directory accordingly.

There is no automated migration to or from the PostgreSQL build yet.
