# View Export & Transforms

rela can convert any markdown-producing view — an entity, a list, a Lua document —
into other formats (PDF, DOCX, ...) using external tools such as `pandoc`,
`weasyprint`, or `typst`. You register a format **once** in the schema and it
becomes available everywhere a view can render markdown.

## Registering transforms

Add a `transforms:` map to `schema.yaml`. Each entry names an external command
that converts markdown to an output format:

```yaml
transforms:
  pdf:
    from: markdown            # the only supported input format (v1)
    command: ["pandoc", "-f", "markdown", "-t", "pdf", "-o", "{out}", "{in}"]
    produces: application/pdf
  odt:
    command: ["pandoc", "-f", "markdown", "-t", "odt", "-o", "{out}", "{in}"]
    produces: application/vnd.oasis.opendocument.text
```

> **Pass the output format explicitly.** `{out}` is a temp file with no
> extension, so a converter that infers its format from the filename (pandoc
> does) needs `-t <format>` — otherwise pandoc warns "Could not deduce format
> from file extension" and silently writes HTML. If your PDF content includes
> characters the default LaTeX engine can't typeset (e.g. `★`), add
> `--pdf-engine=wkhtmltopdf` or another Unicode-capable engine.

Fields:

- **`command`** (required) — an **argv array** (not a shell string). `{in}` and
  `{out}` are substituted with temp file paths rela owns. A command that references
  neither receives its input on stdin and returns output on stdout.
- **`produces`** (required) — the output content-type, echoed into the download
  response. Validated as a well-formed media type at load.
- **`from`** (optional) — the input format; defaults to (and must be) `markdown`.
- **`sandbox.read`** (optional) — project files the command may read, such as a
  LaTeX header or a pandoc template. See
  [Reading project files](#reading-project-files).

The command runs in its own temporary directory, not in the project directory.
On Linux this was always so. On macOS a command used to run in rela's working
directory, often the project; a relative path to a project file there now
fails. Use `sandbox.read` and `{project}` instead.

Registering `docx` above makes a "Word" export appear on every entity view and list
view automatically — no per-view wiring.

### Reading project files

On Linux a transform runs in a sandbox that cannot read the project directory. To give
it a LaTeX header, a pandoc template, a Lua filter, a reference document or a
logo, list the paths under `sandbox.read` and name them through `{project}`:

```yaml
transforms:
  pdf:
    sandbox:
      read: [templates/pdf/]
    command: [pandoc, -H, "{project}/templates/pdf/header.tex",
              "--lua-filter={project}/templates/pdf/filter.lua",
              -o, "{out}", "{in}"]
    produces: application/pdf
```

- `{project}` is replaced by the project directory. It may appear inside an
  argument, but not in `command[0]`: the command must be an installed binary.
- Each path is relative to the project directory and must lie under
  `templates/`. It may not contain `..` or a name that starts with `.`.
  A path may be a file or a directory.
- When commands run confined (Linux or macOS), the listed paths are read-only:
  a command that writes to one fails.
- rela checks each path again before every run. The run fails when a path is
  missing, passes through a symlink, holds a file or directory whose name
  starts with `.`, lies in or holds a nested project (`schema.yaml`), or when
  the listed paths together hold more than 4096 entries.
- `rela validate` reports the same problems.
- The files must be on disk. A packaged SQLite project that keeps its
  `templates/` only in the database cannot list them yet.

Everything under a listed path is readable by anyone who can write an entity
body that gets exported (see [The threat](#the-threat)). List only
configuration, never data. A unix socket under a listed path can be connected
to on Linux.

On macOS the sandbox does not confine reads, so a command can read the whole
project whether or not a path is listed. There `sandbox.read` only provides
`{project}`; writes to the project are still blocked. When the operator runs
commands unconfined, nothing is confined: the command can read and write the
whole project, and `sandbox.read` only provides `{project}`. In both cases, pass `{project}` only as
a direct file argument, never as a search path (pandoc `--resource-path`,
`TEXINPUTS`): from a search path inside the project, an entity body can reach
any project file by a relative path such as `../../.rela/secrets.yaml`.

### The tool must be installed

The command's binary (e.g. `pandoc`) must be on `PATH` where rela runs. A missing
tool surfaces as a clear "not found on PATH" error, and the server logs a warning
at startup for each configured transform whose binary is absent.

## Exporting from the CLI

```bash
rela render TKT-001 --transform pdf --out ticket.pdf
```

`render` uses the built-in entity renderer (title as H1, a property table, resolved
relations, then the body) and pipes it through the named transform. It needs only
the schema, so it works without the data-entry server.

## Exporting from the data-entry app

Entity views, list views and rendered documents carry an **"Export ▾"** menu
populated from the registered transforms. Choosing a format downloads the
converted file.

- **Entity export:** `GET /api/v1/{plural}/{id}/_export?transform=<name>`. For
  a type with faces, `{id}` may be an address such as `POL-1@published`, and the
  export renders that face. The export takes `?world=` like the entity read: a
  bare id resolves to the face the world selects, and linked entities are listed
  as that world shows them.
- **List export:** `GET /api/v1/{plural}/_export?transform=<name>&list=<listId>` —
  exports the whole filtered set (not just the current page) as a table of the list
  view's columns, capped for very large lists (a visible "showing N of M
  (truncated)" line is appended when the cap is hit).
- **Document export:** `GET /api/v1/_documents/{document}/_export?transform=<name>`
  (standalone) or `GET /api/v1/_documents/{document}/{id}/_export?transform=<name>`
  (entity-anchored) — see [Exporting a document](#exporting-a-document).

Export is a property of an already-authorized view: it runs against the same
ACL-scoped read the view itself uses, so an export can never reveal anything the
view could not already show. Relation columns show only neighbor titles the viewer
is permitted to see.

### Exporting a document

A Lua document is already a markdown producer — the on-screen view is that
markdown converted to HTML — so exporting one converts the *same* markdown with
a registered transform instead. Nothing extra is configured: a document gains
every registered format automatically, exactly as an entity or list view does.

```text
GET /api/v1/_documents/sales_review/_export?transform=pdf
GET /api/v1/_documents/release_notes/TKT-001/_export?transform=pdf
```

The two URL shapes mirror the two document kinds: a document declared without an
`entity_type:` is standalone and takes no id, one declared with an `entity_type:`
is rendered about a specific entity. Each shape rejects the other kind rather
than rendering against a missing or guessed entity.

**Export is gated exactly like the render it comes from.** The request passes the
same checks in the same order — the entity read gate (for an anchored document),
the document's `permission:`, and, for a document declaring
`allow_acl_bypass: read`, the elevated-document gate. A document you may view is
a document you may export; a document you may not view returns the same error it
returns on the render route, and the script never runs. There is no separate
"may export" permission and no per-document opt-out, because export reveals
nothing the on-screen document does not.

Two limits worth knowing:

- **Script-only.** A document using a `command:` renderer cannot be exported
  (you get a clear 400). `command:` renderers are handed the entry entity as a
  temp file, which a standalone document does not have; supporting export on one
  document kind but not the other would be a worse contract than supporting
  neither.
- **No caching.** Document renders are per-principal, so an export is produced
  fresh for each request rather than served from the document cache.

As on every other export surface, a request may only choose a registered
transform **name** — never a command, flag, path, or renderer.

> **Bodies are exported as they are rendered.** A document export carries entity
> body content exactly as the on-screen document does. Field-level `visible:`
> redaction applies to entity *properties*, and a document's Lua reads are
> ACL-bound, but entity bodies are not currently redacted on any read-out path —
> so an exported document exposes precisely what its rendered counterpart does,
> no more and no less.

### Attaching an export to an entity

A Lua script can store an export as an attachment with `rela.attach_render`.
It renders a document or a list, converts it with a registered transform, and
writes the file to a `file` property of an entity:

```lua
local att, err = rela.attach_render{
  entity = entity.id, property = "report",
  document = "audit_report", entry = entity.id,
  format = "pdf", filename = "audit-report",
}
```

The render passes the same gates as the export routes above, as the script's
principal: the entity read gate, the document's `permission:`, and the list's
own filters and scope. An elevated document (`allow_acl_bypass`) is refused,
because its output is not bounded by the principal's reads. The file is then
written like an upload: it needs `update` on the target entity, and the
property's MIME rules and scanner apply. The returned table carries the
SHA-256 hash of the stored bytes. `format = "md"` stores the markdown without
a conversion.

The file can be downloaded by everyone who can read the target entity, and
that may be more people than the principal that rendered it. In a background
automation the principal is the action's `run_as` identity, and in a schedule
the task's identity, not the user who triggered it.

The conversion runs in the same confined runner and shared pool as an export.
See the [Lua scripting guide](lua-scripting.md#attach-a-rendered-document-relaattach_render)
for the full contract.

### Custom per-entity rendering

The built-in entity renderer emits the title as an H1, the properties as a
`**name:** value` list, the resolved relations, then the body. To take full
control, give the entity type's view an **`export_render`** script:

```yaml
views:
  book:                       # keyed by entity type
    entry:
      type: book
    export_render: docs/book_card.lua
```

Now "Export as PDF/ODT" on a **book** renders through `book_card.lua` instead of
the built-in renderer — automatically, with nothing extra to pick. The script
runs in document mode (`rela.document.entry_id`, `rela.get_entity`, `rela.md.*`,
…) and its stdout is the markdown fed to the transform:

```lua
local book = rela.get_entity(rela.document.entry_id)
print("# " .. book.properties.title)
print()
print("**Year:** " .. (book.properties.year or "—"))
```

When the exported address names a face, `rela.document.entry_id` is that
address (`POL-1@published`), and `rela.get_entity` on it returns that face.

A type with no `export_render` keeps the built-in renderer. The override runs
only for an entity the caller is allowed to read — export resolves the entity
through the ACL gate first, so a denied caller gets a 404 and the script never
runs.

### Custom per-list rendering

List export has the same escape hatch, configured on the **list** rather than
the entity type — so two lists of the same type can export differently, and the
list that owns the columns and filters also owns its export:

```yaml
lists:
  tickets:
    entity_type: ticket
    columns: [...]
    export_render: docs/ticket_report.lua
```

Now "Export as PDF/ODT" on the **tickets** list renders through
`ticket_report.lua` instead of the built-in column table. The script receives
the rows the server already resolved, plus the resolved query as read-only
context:

```lua
print("# " .. rela.document.list_id .. " report")
if rela.document.query.filters.status then
  print("_status: " .. rela.document.query.filters.status .. "_")
end
print()

for _, row in rela.document.rows() do
  print("## " .. row.properties.title)
  print(row.content or "")
end

if rela.document.truncated then
  print(("\n_Showing %d of %d._"):format(rela.document.count, rela.document.total))
end
```

What a list render sees on `rela.document`:

| Field | Meaning |
|---|---|
| `list_id`, `entity_type` | which list, over which type |
| `rows()` | iterator over the rows — `for _, row in rela.document.rows() do` |
| `row(i)` | one row by 1-based index, or nil |
| `count` | rows this render can see (post-cap) |
| `total`, `truncated` | rows before the cap, and whether it applied |
| `query.q`, `query.filters`, `query.sort` | the resolved request, read-only |
| `entry_id` | **absent** — a list render has no entry entity |

Two contracts worth knowing:

- **Render the rows you are given.** `rela.document.rows()` is exactly the
  ACL-scoped, filtered, sorted, capped set the on-screen list resolved. Building
  your own set with `rela.list_entities` would silently ignore the filters the
  user actually had applied and escape the row cap, so an export would stop
  matching the view it came from. Narrowing, grouping, or sorting the given rows
  in Lua is fine — that is the intended way to shape the output.
- **Rows are materialized lazily**, one at a time, so a large export stays flat
  in memory. Each call to `rows()` starts a fresh walk, so you may iterate more
  than once (to total, then to emit); each walk re-materializes, which costs CPU
  rather than memory. Use `count` and `row(i)` when you only need a length or
  one row.

A list with no `export_render` keeps the built-in column table. As with entity
export, the override is config-selected — a request may choose a transform
*name*, never a renderer.

## Security

### The threat

Export feeds **attacker-influenceable content** — an entity body is free markdown
writable by anyone with write access — into a **third-party document converter**
running on your server. That is a real attack surface, not a theoretical one:

- **SSRF (verified).** Converters fetch remote resources by design. A body
  containing `![x](http://169.254.169.254/…)` makes the *server* issue that
  request, from its own network position — cloud metadata, internal services.
  Pandoc's own manual documents this for HTML input.
- **Local file disclosure (verified).** A body carrying a raw LaTeX block —
  ` ```{=latex} \input{/etc/passwd} ``` ` — makes the TeX engine read that file
  and **embed its contents into the exported PDF**, which then lands with
  whoever downloaded it. No network required. `pandoc --sandbox` does not stop
  it; its manual exempts PDF production.
- **Parser RCE.** Converters are large C/C++/TeX codebases with CVE history.
  `wkhtmltopdf` is **unmaintained** and has a known unpatched file-read whose
  `--disable-local-file-access` mitigation is bypassable — avoid it.
- **Resource exhaustion.** A crafted document can drive a converter to consume
  unbounded memory, fork endlessly, or fill the disk.

This matters most for **network deployments**, where a remote user with write
access can reach the server's network. For purely local CLI use the bar is
lower — someone who can run `rela` can already run anything.

### What rela does about it

Commands run **confined**, and this is enforced in one shared place
(`internal/cmdexec`) so attachment processing gets the identical guarantees:

| Control | Mechanism |
|---|---|
| No network | Linux: bubblewrap (`--unshare-all`). macOS: `sandbox-exec` (`deny network*`) |
| Writes | only the run's own temp dir |
| Reads (**Linux only**) | the binary and library directories, a transform's own `sandbox.read` paths, plus the paths the operator lists for the command's purpose (`RELA_SANDBOX_TRANSFORM_READ_PATHS`, `RELA_SANDBOX_SCAN_READ_PATHS` or `RELA_SANDBOX_CHECK_READ_PATHS`) — nothing else is present, including the project directory, `/home` and `/root`. On macOS the same lists only select which unix sockets a command may connect to |
| Memory / processes / file size / CPU | `RLIMIT_AS` / `NPROC` / `FSIZE` / `CPU` (Linux) |
| No orphaned helpers | the whole process group is killed at the deadline |
| Concurrency | a bounded pool caps simultaneous conversions |
| Wall clock + output size | per-command timeout and cap |

**Fail closed.** Where no sandbox mechanism exists (Windows, BSD, or a Linux
kernel without unprivileged user namespaces), commands **refuse to run** rather
than run unconfined. This blocks command execution only — the server still starts
and everything that doesn't shell out keeps working. An operator who provides
isolation another way (a locked-down container, a no-egress network policy) can
explicitly accept unconfined execution. The startup log states the posture.

### Sandbox read paths

On Linux a confined command can read only `/usr`, `/bin`, `/sbin` and `/lib*`.
rela adds nothing else on its own. Whatever else a command needs depends on the
distro and the tools you installed, so you list it, separated by `:` like
`PATH`. There is one list per kind of command, so a path one kind needs is not
exposed to the other:

| Variable | `rela-server` flag | Applies to |
|---|---|---|
| `RELA_SANDBOX_TRANSFORM_READ_PATHS` | `--sandbox-transform-read-paths` | export transforms, attachment transform steps, document commands |
| `RELA_SANDBOX_SCAN_READ_PATHS` | `--sandbox-scan-read-paths` | attachment scans; see [attachment-security.md](attachment-security.md) |
| `RELA_SANDBOX_CHECK_READ_PATHS` | none; `rela analyze prose` reads the variable | prose checkers; see [checkers.md](checkers.md) |

Each flag defaults to its variable. The CLI (`rela render`) and rela-desktop
read the same variables.

The variables are read by each process. Set them for every process that runs a
converter or scanner: the server unit, and any `rela` command run from a shell,
a timer or a deploy script. A shared systemd `EnvironmentFile=` keeps them equal.

For `pandoc` with `xelatex` on Debian 13:

```sh
RELA_SANDBOX_TRANSFORM_READ_PATHS=/etc/paperspecs:/var/lib/texmf
```

| Path | Needed by |
|---|---|
| `/etc/paperspecs` | libpaper2; without it `xdvipdfmx` stops with `Unrecognized paper format: a4` |
| `/var/lib/texmf` | TeX Live's generated configuration; without it the PDF build fails |

`xelatex` finds fonts under `/usr/share/fonts` without `/etc/fonts`. Other
converters may need more:

- Converters that use fontconfig (rsvg-convert, weasyprint, wkhtmltopdf,
  Ghostscript) need `/etc/fonts` and `/var/lib/fontconfig`. Without them they
  do not fail; they fall back to other fonts or print empty boxes. Check the
  output, not only the exit status.
- A tool reached through a Debian alternatives symlink (`awk`, `java` for
  pdftk-java) needs `/etc/alternatives`. Without it the command fails with
  `No such file or directory`.

A missing path is skipped. The startup log lists the paths in effect, and warns
when a scan or transform is configured but its list is empty.

Every path in the transform list is exposed to **every** transform command, and
each of them may be fed untrusted content:

- **Files are readable.** A raw LaTeX block can make the converter embed a
  readable file into the export. List single files where a directory holds
  anything sensitive.
- **Unix sockets are connectable.** A read-only bind does not stop a connect.
  Keep daemon sockets, such as clamd's, out of this list; they belong in the
  scan list. List a socket file, never its directory: `/run` and `/var/run` also
  hold the database, docker and D-Bus sockets.

rela refuses the same paths in both lists. It refuses, with a warning:

- `/proc` and `/dev`, and any path inside them;
- any path that is or contains `/tmp`, the temp directory, `/etc`, `/run`,
  `/var/run`, `/var/lib`, `/home` or `/root` (so `/`, `/var` and `/var/lib`
  are refused, but `/var/lib/texmf` and `/etc/paperspecs` are not).

Symlinks are followed before this check. rela-server, rela-desktop and
`rela render` also refuse to start when a listed path is the project
directory, contains it, or lies inside it.

They also refuse to start when a secrets file of the project can be read
inside the sandbox: when `.rela/secrets.yaml`, or the systemd credential rela
reads in its place, lies under `/usr`, `/bin`, `/sbin`, `/lib*` or a listed
path. A project under `/usr/src/app` with a `.rela/secrets.yaml` is refused for
this reason. Keep the project out of those directories, or load the secrets
through a systemd credential (`rela secrets credential-name` prints its name)
and delete `.rela/secrets.yaml`.

This check covers the secrets only. With the fs or sqlite backend the project
directory also holds the data (entity files or `.rela/rela.db`), so on those
backends keep the project out of these directories as well.

Do not list a socket in a directory that other users can write to, such as
`/tmp`. While the daemon is down, any local user could create a fake socket
there, and a fake scanner that always answers "clean" lets infected uploads
through.

**Upgrading from a release with built-in paths.** Earlier releases bound
`/etc/fonts`, `/etc/alternatives`, `/var/lib/texmf` and `/var/lib/fontconfig`
on every host, and clamd's socket and `clamd.conf` for virus scans only. To
keep the converter paths, set:

```sh
RELA_SANDBOX_TRANSFORM_READ_PATHS=/etc/fonts:/etc/alternatives:/var/lib/texmf:/var/lib/fontconfig
```

Add `/etc/paperspecs` for a PDF export on Debian 13. Then remove what your
converters do not need. If you scan uploads, set
`RELA_SANDBOX_SCAN_READ_PATHS` to the clamd paths from
[attachment-security.md](attachment-security.md).

> **Converter flags are not a substitute.** `pandoc --sandbox` restricts pandoc's
> own file access but explicitly **does not cover PDF production** — the PDF
> engine is a separate process outside it. Verified: with `--sandbox`, a
> markdown-to-PDF run still performed the outbound fetch *and* still read a local
> file via `\input`. Use it as defence-in-depth, not as the control.

**macOS does not confine reads.** Write and network restrictions work there, but
the read allowlist is Linux-only (on macOS each list only allows connects to the
unix sockets it names): `sandbox-exec`'s profile language is
undocumented and deprecated, and a read-restricting profile could not be made to
behave consistently. On macOS a crafted document can therefore still disclose
server-readable files into an export. Treat macOS as a development tier and run
untrusted content through the Linux tier.

### Access control

- **Entity-level ACL**: export sits downstream of the same read gate as the
  entity view — an entity the caller may not read is an indistinguishable 404,
  and relation groups / relation columns only ever show visible neighbors.
- **Field-level redaction**: exports are field-redacted like every other
  read-out surface. The markdown handed to a converter is built from a
  redacted copy of the entity: a property
  hidden from the caller by a `visible:` policy appears in no exported cell,
  heading, or filename — a hidden display property falls back to the entity
  ID, including for visible neighbors whose titles are hidden.
- **`export_render:` override scripts** run under the **caller's principal**
  (`rela.principal` reflects the requesting user, and the render is
  attributable/cancellable), and their *own* reads are
  ACL-bound too: `rela.get_entity`, `rela.list_entities`, `rela.search`,
  `rela.get_relations` and the trace bindings all return the caller's view —
  hidden entities absent, hidden properties redacted. An override script
  therefore cannot widen an export past what the requester may see.
  - `rela.get_relations` is **peer-gated**: a relation appears only when
    *both* endpoints are visible, so an empty result means "none you may
    see", not "no such edges".
  - `rela.update_entity`'s read-before-write is deliberately **not**
    redacted — reading a redacted copy there would erase the caller's hidden
    properties on save. Writes remain gated by the ACL as before.
  - A **list** override (`lists.<id>.export_render`) receives its rows from
    the server, already row-gated and field-redacted by the same read the
    on-screen list uses — the script never queries for them. That is why an
    export always matches the view it came from, and why the row cap still
    bounds it.

### Other notes

- Transform commands come from project config (`schema.yaml`) — the same trust
  level as attachment scan/transform commands and schedules. A request may only
  choose a registered transform **name**; it can never supply a command, flag, or
  path.
- Commands run as an **argv array with no shell** (`{in}`/`{out}` are rela-chosen
  temp paths).
- Exported downloads are served defensively (forced download, `nosniff`, a
  sandboxing CSP, `no-store`) because the produced bytes embed user content.
- Prefer `-f commonmark_x` over `-f markdown` for untrusted input: pandoc's
  manual notes it is far less prone to pathological parsing performance.

## Not yet supported (v1 limits)

- Format chaining (e.g. markdown → HTML → PDF) — each transform is a single step.
- Asynchronous export for slow converters (LaTeX / LibreOffice) — exports run
  synchronously within the request.
- A per-view configurable row cap for list export.
- Exporting a document that uses a `command:` renderer (script-only for now —
  see [Exporting a document](#exporting-a-document)).
