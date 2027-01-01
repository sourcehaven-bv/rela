---
id: GUIDE-cli-reference
type: guide
title: "CLI Reference"
status: published
order: 3
audience: intermediate
summary: "Complete command reference"
---

Complete reference for all rela commands.

## Global Options

These options work with any command:

| Option          | Description                                                          |
| --------------- | -------------------------------------------------------------------- |
| `-p, --project` | Project directory (default: auto-detect from cwd, or `RELA_PROJECT`) |
| `-o, --output`  | Output format: `table` (default) or `json`                           |
| `-v, --verbose` | Enable verbose output                                                |
| `-q, --quiet`   | Suppress non-essential output                                        |
| `--run-as`      | Act as a job identity; see [Acting as a job identity](#acting-as-a-job-identity) |
| `-h, --help`    | Show help for any command                                            |

## Environment Variables

| Variable       | Description                                                      |
| -------------- | ---------------------------------------------------------------- |
| `RELA_PROJECT` | Default project directory when `--project` flag is not specified |
| `RELA_TOKEN_KEY` | Key that seals stored OAuth tokens, when `token_key` is not in `.rela/secrets.yaml` |
| `RELA_RUN_AS` | The job identity commands act as, like `--run-as` |

### Acting as a job identity

By default a command acts as the user in `$USER` (`%USERNAME%` on Windows).
`--run-as NAME`, or `RELA_RUN_AS=NAME` in the environment, makes it act as a
job identity instead, such as a cron job or an agent:

```bash
RELA_RUN_AS=integration:triage-bot rela channel post TKT-12 room text -P body="Triaged"
```

- The name must start with `system:` or `integration:`, followed by
  lowercase ASCII letters, digits, `-` and `_` (a `system:` name may have
  more segments separated by `:`, such as `system:job:nightly`). A person's
  name is refused, and so are rela's own identities: `system:realtime`,
  `system:scheduler`, `system:automation`, `system:provisioner`,
  `system:mail`, `system:fs-import`, `system:gc-sweep`, `system:perf-seed`,
  and the `system:webhook:` and `system:subscription:` names.
- The identity has no principal type and no roles of its own. `acl.yaml`
  decides what it may do through its `assignments`, so give it one.
- This is attribution, not authentication. A local user can name any job
  identity, and can edit `acl.yaml` too. The graph audit log records your OS
  user as `asserted_by` next to the identity, so the write can be traced to
  who ran it. The OS user is the account of the process's user id, not
  `$USER`, or `uid:N` when the id has no account. Version history and
  channels record the identity and tool only.
- A command that writes prints `acting as NAME (asserted by USER)` on stderr,
  unless `--quiet` is given.
- The name is checked only for a command that acts as someone. `rela version`,
  `rela init` and the other commands that act as no one ignore
  `RELA_RUN_AS`, so a value left in the environment does not break them. They
  refuse the `--run-as` flag, also when it names the same identity as
  `RELA_RUN_AS`. Of the `db` commands, `db load` and
  `db import-fs` act as the identity; the others act as no one.
- `rela scheduler` refuses it: each task names its own identity with `run_as`
  in `schedules.yaml`. `rela-server` and `rela-desktop` refuse to start while
  `RELA_RUN_AS` is set.
- `rela mcp` acts as the identity too, with tool `mcp`.

When `$USER` is not set, as under cron or systemd, the user is `unknown` and
writes are refused. Set `$USER`, or set `RELA_RUN_AS` to a job identity. A
`$USER` that starts with `system:` or `integration:`, in any letter case, is
refused: a job identity can only be named with `--run-as`. So is a `$USER`
with an invisible character in it. A `$USER` with letters from another script
that look like ASCII ones is not caught.

## Project Configuration

Project-level settings are stored in `.rela/config.yaml`. This file is optional; defaults are used
when it doesn't exist.

```yaml
formatting:
  line_width: 80 # Maximum line width for paragraph wrapping (default: 80)
validation: advisory # advisory (default) or strict
```

| Setting                 | Description                                                   | Default    |
| ----------------------- | ------------------------------------------------------------- | ---------- |
| `formatting.line_width` | Maximum line width for paragraph wrapping                     | 80         |
| `validation`            | Validation mode of this deployment: `advisory` or `strict`    | `advisory` |
| `remote_mcp.enabled`    | Serve rela-server's HTTP MCP endpoint: `true` or `false`      | unset      |
| `remote_mcp.tools`      | `allow` and `deny` lists of tools the HTTP MCP endpoint serves | every tool |

The `remote_mcp` settings are described in
[mcp-server.md](mcp-server.md#turning-it-on-and-off).

### Validation mode

The validation mode decides what a write does with a missing required property,
a value of the wrong type, or a value that is not allowed, such as a value
outside an enum.

- `advisory`: the write succeeds and reports the problem as a warning. This is
  the default. It suits a project whose files are also edited by hand or by
  git, because such files may already hold these states.
- `strict`: the write is refused with `422 validation_failed`. The response
  lists each failure in `errors[]`, with a JSON pointer to the property. Use it
  on a deployment where the web app, the API or MCP is the only way data gets
  in.

The `RELA_VALIDATION` environment variable overrides the file. An unknown value
stops the server or command at startup. The mode is a deployment setting, so it
is not in `schema.yaml`: two deployments of the same schema may use different
modes.

In both modes, an error in the structure of the entity (an unknown type, or an
ID with the wrong prefix) refuses the write, and a rule declared
`enforce: write` refuses a write that breaks it (see the schema reference,
"Enforcing a rule on write").

Strict mode checks the state that is stored:

- An update is checked after its update triggers ran, so a trigger that
  fills a required property lets the update pass.
- A create is checked before its `created` triggers run, because the
  create is stored first. A property that only a `created` trigger sets
  cannot be required in strict mode. Give it a template default instead.
- The create dry run (`?dry_run=true`, used by the create form) and the
  task-item conversion preview always report warnings, because they exist to
  list the fields that are still empty.
- The whole stored state is checked, not only the properties the write
  changes. A row stored before strict was turned on, with a missing required
  property, refuses every update until that property is filled. Run
  `rela analyze properties` and fix those rows before you switch to strict.
- `rela import` and data migrations write to the store directly
  and are not checked.

## Entity addresses

A command that reads one entity takes an address. For a type without faces,
the address is the entity ID, such as `REQ-001`. For a type with faces, write
`ID@face`, such as `DOC-1@draft`, to name one face.

A bare ID of an entity with faces reads the face the default world selects.
Without declared worlds, the generated default world tries the type's faces
in declaration order. When the default world selects none of the entity's
faces, the command stops and lists the faces to choose from:

```text
$ rela show DOC-1
address one face: DOC-1 has faces; name one: DOC-1@draft, DOC-1@published
```

A command that writes (`update`, `attach`, `detach`, `link`, `unlink` on a
content-scoped relation) does not pick a face by rank. A bare ID writes the one
face the default world admits; when it admits several, or none, the command
stops and lists them. `rela create --face` names the face of a new entity, and
a faced type requires it.

The `acl can` and `acl who-can` reports answer per entity, so they take the
bare ID of a faced entity and refuse `ID@face`. `acl can-relation --from`
accepts `ID@face` for the tail of a content-scoped edge.

## Commands

### rela playground

Create a temporary local project and add the records from its starter guide.
The default tasks playground links a landing page task to the website relaunch.

```bash
rela playground
rela playground --template crm -o json
```

Choose `tasks`, `crm`, `inventory`, `knowledge-base`, `isms` or `blank`.
The blank template contains a single item. The others have two linked records.
JSON output contains the project directory in `root` and the generated IDs in
`records`. Use the same binary to inspect the new project.

```bash
root=$(rela playground -o json | jq -r .root)
rela --project="$root" show TASK-001
rela --project="$root" trace path TASK-001 PROJ-001
```

The command always creates a new directory under the system temporary
directory. It ignores the current project and any configured database URL.
Use a filesystem or SQLite build. PostgreSQL and in-memory builds refuse
this command. Keep the directory while experimenting, then remove it when
finished. The operating system may clean up temporary files at any time.

---

### rela init

Initialize a new rela project.

```bash
rela init
rela init -p /path/to/project
rela init --template tasks
```

Creates:

- `schema.yaml` - Default configuration
- `entities/` - Entity storage directory
- `relations/` - Relation storage directory
- `.rela/` - Cache directory (added to `.gitignore` if present)

Choose a bundled schema with `--template`. The default is `architecture`. Use
`tasks` for projects and tasks, `crm` for companies and contacts, `inventory`
for locations and assets, `knowledge-base` for topics and articles, or `isms`
for risks and controls. These starters define two linked types and a draft,
active and archived lifecycle. They create no records. Choose `blank` for one
editable item type. Existing projects are preserved.

Each of these six alternatives to `architecture` includes `app.yaml` with
forms and lists, a `START_HERE.md` guide and an isolated example. From the
project directory run `rela doctor` and
`rela test --require-tests tests/starter.test.lua`. The test leaves no
records behind. Initialization stops if a starter file already exists.

---

### rela doctor

Check the local configuration without opening the data store.

```bash
rela doctor
rela doctor -o json
```

The report covers the schema and its expressions, app, access policy, workflows,
scheduled mail, connections, subscriptions, remotes, imports and transform read
paths. Doctor compiles schema transitions, flows, triggers and save hooks. It
checks step actions and forms without executing them or reading stored entities.

Each JSON entry has a `name`, a `status` of `ok`, `error` or `skipped`, and an
optional `detail` with the diagnostic. Workflow warnings appear in `detail`
without failing the check. An absent optional file is skipped.
Fix schema and access policy errors first and rerun to evaluate dependent checks.
A failed check exits with code 1. Use `rela validate --check all` for additional
checks including stored data.

---

### rela apps new

Scaffold a new custom data-entry app (see the data-entry guide's "Custom apps"
section).

```bash
rela apps new my-dashboard
```

Creates `apps/<id>/index.html` — a working starter that links the bridge SDK
(`_rela.js`) and the optional theme (`_rela.css`), reads data via
`rela.list(...)`, and renders a result. Edit it, then open `/app/<id>` in the
data-entry server. The `<id>` must match `^[a-z0-9_-]{1,64}$` and becomes the
folder name and route; it errors if the app already exists.

---

### rela create

Create a new entity.

```bash
rela create <type> [flags]
```

**Arguments:**

- `type` - Entity type (e.g., `requirement`, `decision`, `solution`, `component`)

**Flags:**

| Flag              | Description                                                                    |
| ----------------- | ------------------------------------------------------------------------------ |
| `-s, --status`    | Entity status (default: the schema's declared default, if any)                 |
| `-p, --priority`  | Entity priority                                                                |
| `--id`            | Custom entity ID (required for string ID types, auto-generated for sequential) |
| `-P, --property`  | Set a property (format: key=value, can be repeated)                            |
| `-b, --body`      | Markdown body content for the entity                                           |
| `-B, --body-file` | Read body content from file (use `-` for stdin)                                |

Set the title (and any other property) with `-P`, e.g. `-P title="..."`.

> **Removed:** `create` no longer has a `-t, --title` flag. It used to write
> into the entity type's _display_ property, which is not always `title` (a
> project may name it `naam`/`label` or set `display_property`). If you relied
> on `--title` writing into a non-`title` display property, set that property
> directly: `-P <yourprop>="..."`. (`rela update -t` is unaffected — it always
> wrote the literal `title` property.)

**Templates:**

If a template exists at `templates/entities/<type>.md`, its frontmatter values are used as defaults
and its content is applied to the new entity. CLI flags override template defaults.
See [rela template](#rela-template) for creating templates.

**ID Types:**

Entity types can have either sequential or string IDs (configured in `schema.yaml`):

- **Sequential** (default): IDs are auto-generated (`REQ-001`, `REQ-002`, etc.)
- **String**: IDs must be provided with `--id` flag

```bash
# Sequential ID type (auto-generated)
rela create requirement -P title="System must scale to 1000 users"
# Creates REQ-001

# String ID type (requires --id)
rela create component --id auth-service -P title="Authentication Service"
# Creates auth-service
```

**Examples:**

```bash
# Create with auto-generated ID (sequential types)
rela create requirement -P title="System must scale to 1000 users"

# Use type alias
rela create req -P title="Short form works too"

# With status and priority
rela create requirement -P title="Security audit" --status proposed --priority high

# With custom ID (works for both sequential and string types)
rela create requirement -P title="Custom ID" --id REQ-CUSTOM-001

# String ID type (--id is required)
rela create component --id user-service -P title="User Service"

# With custom properties
rela create control -P title="Access Control" -P "iso27001=A.5.15" -P "owner=Security Team"

# With body content
rela create requirement -P title="Auth feature" --body "## Description\n\nUser authentication."
```

---

### rela list

List entities with optional filtering.

```bash
rela list [type] [flags]
```

**Arguments:**

- `type` - Entity type to filter by (optional, shows all if omitted)

**Flags:**

| Flag       | Description                                                    |
| ---------- | ------------------------------------------------------------- |
| `--filter` | Filter by a predicate expression (recommended)                |
| `--where`  | Filter by property, legacy syntax (repeatable, AND). Deprecated — prefer `--filter`. |
| `--sort`   | Sort by property (or `id`, `modified`)                        |
| `--desc`   | Sort descending                                               |

**`--filter` (predicate expressions):**

`--filter` takes a boolean predicate over the entity's fields, so it can
express conditions the legacy `--where` cannot — notably `or` and grouped
logic:

```bash
rela list ticket --filter "entity.status == 'ready' and entity.priority > 3"
rela list ticket --filter "entity.status == 'done' or entity.priority > 8"
```

Comparisons are typed by the property's declared schema type (integers and
decimals compare numerically, dates instant-granularly). Host functions are
available for pattern matching: `match(field, glob)`, `regex(field, re)`,
`fuzzy(field, target)`, and `contains(list_field, value)`.

Date arithmetic is available too, so a condition can be relative to the
current day rather than to a hard-coded date:

| Function | Returns | Meaning |
| -------- | ------- | ------- |
| `today()` | date | The current day, at UTC midnight |
| `now()` | datetime | The current time in UTC, in whole seconds |
| `days_between(a, b)` | number | Whole days from `b` to `a`; positive when `a` is later |
| `date_add(d, n, unit)` | date | `d` shifted by `n` (may be negative); `unit` is `day`, `week`, `month` or `year` |
| `rrule_next(rule, after)` | date | The first occurrence of an RRULE strictly after `after` |

```bash
# due within a week (and anything already overdue)
rela list taak --filter "days_between(entity.due, today()) <= 7"

# strictly overdue
rela list taak --filter "days_between(entity.due, today()) < 0"

# a three-day grace period has lapsed
rela list taak --filter "date_add(entity.due, 3, 'day') < today()"

# a datetime that has passed
rela list toegang --filter "entity.valid_until ~= nil and entity.valid_until < now()"
```

A date-only value compares as 00:00:00 UTC of its day, so it can be compared with a
`datetime` and with `now()`. An ordered comparison on an unset property is an
error; guard it with `entity.due ~= nil and …`. The deprecated `--where` flag
accepts `$today`, `$today+7d`, `$today-2w`, `$tomorrow`, `$yesterday` and
`$now` as values on a date or datetime property. Quote them with single
quotes so the shell does not expand them: `--where 'due<$today'`.

`days_between` and `date_add` use the UTC day of each value, so their results
are whole days, whatever time component or timezone the stored value has. A
plain comparison such as `entity.valid_until < now()` compares instants.

`date_add` accepts `day`, `week`, `month` and `year`. Month and year
arithmetic **clamps to the last valid day** of the target month rather than
spilling into the next one:

| Expression | Result |
| ---------- | ------ |
| `date_add('2026-01-31', 1, 'month')` | `2026-02-28` |
| `date_add('2028-01-31', 1, 'month')` | `2028-02-29` (leap year) |
| `date_add('2026-03-31', -1, 'month')` | `2026-02-28` |
| `date_add('2028-02-29', 1, 'year')` | `2029-02-28` |

Clamping is stated rather than inherited: Go's own `AddDate` would normalize
January 31 + 1 month to **March 3**, silently turning "the last of every
month" into "the 3rd of every other month".

Note that clamping is lossy — chaining month steps from a month-end date does
not recover the original day (`Jan 31 → Feb 28 → Mar 28`). For a true
"last day of every month" schedule use `rrule_next` with an RRULE, which
models that directly.

`rrule_next` errors when the rule is malformed _or_ when it has no
occurrence left (a `COUNT` reached, an `UNTIL` passed); the two messages
differ so a finished schedule is distinguishable from a typo.

`--filter` also accepts `related(...)`, which filters on the entities at the
other end of a relation. The CLI runs with operator trust, so every entity
counts. It makes one store query per traversal, whatever the number of rows.

```bash
# tickets with no owner
rela list ticket --filter "not related(entity, 'owned-by')"

# features with at least one open ticket
rela list feature --filter "related(entity, 'implementedBy', { status = 'open' })"
```

See [Where `related(...)` works](schema.md#where-related-works) for the
path and constraint syntax.

**`--where` (legacy, deprecated):**

`--where` is transpiled to a predicate internally; prefer `--filter`. It
supports these comparison operators:

| Operator | Description                     | Example                             |
| -------- | ------------------------------- | ----------------------------------- |
| `=`      | Exact match (supports `*` glob) | `--where "status=draft"`            |
| `!=`     | Not equal                       | `--where "status!=done"`            |
| `<`      | Less than (date/number)         | `--where "due_date<2025-03-01"`     |
| `<=`     | Less than or equal              | `--where "priority<=2"`             |
| `>`      | Greater than                    | `--where "risk_score>5"`            |
| `>=`     | Greater than or equal           | `--where "valid_until>=2025-01-01"` |
| `=~`     | Regex match                     | `--where "title=~^Auth"`            |
| `~`      | Fuzzy match                     | `--where "title~authentcation"`     |

**Glob Patterns:**

Use `*` in equality matches for wildcard matching:

```bash
rela list control --where "iso27001=A.9.*"    # Matches A.9.1, A.9.2.1, etc.
rela list --where "title=User*"               # Titles starting with "User"
```

**Fuzzy Matching:**

The `~` operator performs fuzzy (typo-tolerant) matching:

```bash
rela list --where "title~authentcation"       # Finds "authentication" despite typo
```

**Examples:**

```bash
# List all entities
rela list

# List by type (plural or singular)
rela list requirements
rela list requirement
rela list req

# Filter by property value
rela list control --where "status=implemented"

# Multiple filters (AND logic)
rela list control --where "status=implemented" --where "applicability=applicable"

# Date comparison
rela list evidence --where "valid_until<2025-02-01"

# Integer comparison
rela list risk --where "risk_score>=5"

# Sort by property
rela list control --sort iso27001
rela list evidence --sort valid_until --desc

# JSON output
rela list -o json
```

---

### rela show

Display detailed information about an entity.

```bash
rela show <id>
```

**Arguments:**

- `id` - Entity ID to show, or `ID@face` for a type with faces (see
  [Entity addresses](#entity-addresses))

Shows the entity's properties plus all incoming and outgoing relations. For
`ID@face`, the outgoing relations are the ones that face owns.

**Examples:**

```bash
rela show REQ-001
rela show DEC-042 -o json
rela show DOC-1@draft
```

---

### rela update

Update an entity's properties.

```bash
rela update <id> [flags]
```

**Arguments:**

- `id` - Entity ID to update

**Flags:**

| Flag                | Description                                             |
| ------------------- | ------------------------------------------------------- |
| `-t, --title`       | New title                                               |
| `-s, --status`      | New status                                              |
| `-p, --priority`    | New priority                                            |
| `-d, --description` | New description                                         |
| `-P, --property`    | Set a property (`key=value`, repeatable)                |
| `-U, --unset`       | Remove a property entirely (repeatable)                 |
| `-b, --body`        | Replace the markdown body                               |
| `-B, --body-file`   | Read the body from a file (`-` for stdin)               |
| `--clear-body`      | Remove the markdown body                                |
| `--rows`            | Row operations for rows properties, as JSON             |
| `--rows-file`       | Read the `--rows` JSON from a file (`-` for stdin)      |
| `--strict`          | Exit 1 if soft validation warnings are surfaced         |

At least one flag is required.

**Updates are targeted.** Only the properties you name are changed;
everything else on the entity is left exactly as it was. There is no need
to re-supply fields you are not editing, and no risk of blanking them by
omission.

**`-P key=` and `-U key` are different.** `-P key=` _sets the property to
the empty string_ (the key remains, with an empty value). `-U key` _removes
the property altogether_. Use `-U` when you mean "this no longer applies";
use `-P key=` when you mean "this is known to be blank".

`-B/--body-file` is honored even when the file is empty — naming a source is
an explicit instruction. Use `--clear-body` when you mean to clear the body,
and note the two cannot be combined.

**Examples:**

```bash
# Update status — every other property is untouched
rela update REQ-001 --status accepted

# Update multiple fields
rela update DEC-042 --title "Revised title" --status proposed

# Set an arbitrary property
rela update REQ-001 -P owner=alice

# Set a property to the empty string (key kept)
rela update REQ-001 -P owner=

# Remove a property entirely (key gone)
rela update REQ-001 -U owner

# Replace the body, then clear it
rela update REQ-001 --body "New notes"
rela update REQ-001 --clear-body

# Change one row of a rows property by its key
rela update ORD-7 --rows '{"lines":[{"op":"update","key":"a1","values":{"qty":3}}]}'
```

`--rows` takes the row operations described under
[row keys and row operations](schema.md). A property named in `--rows` cannot
also be named by `-P` or `-U`.

---

### rela delete

Delete an entity.

```bash
rela delete <id> [flags]
```

**Arguments:**

- `id` - Entity ID to delete

**Flags:**

| Flag          | Description               |
| ------------- | ------------------------- |
| `-f, --force` | Skip confirmation prompt  |
| `--cascade`   | Also delete related links |

Without `--cascade`, deletion fails if the entity has relations.

**Examples:**

```bash
# Interactive confirmation
rela delete REQ-001

# Skip confirmation
rela delete REQ-001 --force

# Delete entity and all its relations
rela delete REQ-001 --cascade
```

---

### rela history

Show an entity's version history, or print a past version's snapshot for piping
to a diff tool. **PostgreSQL and SQLite builds** — content versioning is a
database-backend capability (filesystem projects use git for the same
purpose); on other builds this reports that the backend does not support
history.

```bash
rela history <address> [--version N]
```

**Arguments:**

- `address` - Entity ID, or `ID@face` for a type with faces. It may name a live
  or an already-deleted entity.

Each face of an entity has its own history, so on a type that declares
`faces:` the address must name the face (`rela history POL-1@draft`). A bare id
of a faced entity is refused, and the error lists the faces the id has.

**Flags:**

- `--version N` - Print the full snapshot for version ordinal N (as JSON)
  instead of the timeline, so it can be piped to an external diff tool

Each timeline row shows the version number, timestamp, operation
(create/update/rename/delete), and the principal (user + tool) that made the
change. For a change that came from an accepted proposal it also shows the
proposer and the changeset. Reading a deleted entity's history requires the `history:read`
permission (see the ACL guide).

**Examples:**

```bash
rela history TKT-42                       # the version timeline
rela history TKT-42 --version 3           # print version 3's snapshot

# Diff two versions with any external tool (Unix-style):
diff <(rela history TKT-42 --version 3) <(rela history TKT-42 --version 5)
```

---

### rela restore

Restore an entity's content and properties to a past version. **PostgreSQL
and SQLite builds.** The restore is applied as a normal write — authorized, validated,
audited, and itself recorded as a new version (history is never rewritten). If
the entity was deleted, it is re-created at the same id.

```bash
rela restore <address> <version>
```

**Arguments:**

- `address` - Entity ID, or `ID@face` for a type with faces. A restore writes
  the named face only; a deleted face is re-created at that face.
- `version` - The version ordinal to restore to (see `rela history <address>`)

Only entity content and properties are restored; the entity's relations
as-of that version are versioned separately (see `rela relation-history`).

**Examples:**

```bash
rela restore TKT-42 3
```

---

### rela relation-history

Show a relation's version history, or print a past version's snapshot for piping
to a diff tool. A relation is addressed by its three-part key. **PostgreSQL and
SQLite builds** (filesystem projects use git). Relations carry their own properties and
markdown body, versioned with the same time-machine model as entities.

```bash
rela relation-history <from> <type> <to> [--version N]
```

**Arguments:**

- `from` - Source entity ID (the relation's `from`)
- `type` - Relation type (e.g. `blocks`)
- `to` - Target entity ID (the relation's `to`)

**Flags:**

- `--version N` - Print the full snapshot for version ordinal N (as JSON) for
  piping to an external diff tool, instead of the timeline

Each row shows the version, timestamp, operation (create/update/rename/delete),
and principal. For a change that came from an accepted proposal it also shows
the proposer and the changeset. A rename row shows the pre-rename endpoints so a renamed edge's
history reads as one continuous timeline. Reading a relation's history requires
read access to **both** endpoints (a deleted relation requires `history:read`).

**Examples:**

```bash
rela relation-history TKT-42 blocks TKT-99

# Diff two versions with any external tool (Unix-style):
diff <(rela relation-history TKT-42 blocks TKT-99 --version 2) \
     <(rela relation-history TKT-42 blocks TKT-99 --version 4)
```

---

### rela relation-restore

Restore a relation's content and properties to a past version. **PostgreSQL and
SQLite builds.** Applied as a normal write (authorized, validated, audited, re-versioned).
If the relation was deleted it is re-created — which fails with a conflict if an
endpoint entity no longer exists.

```bash
rela relation-restore <from> <type> <to> <version>
```

**Arguments:**

- `from` / `type` / `to` - The relation's three-part key
- `version` - The version ordinal to restore to (see `rela relation-history`)

**Examples:**

```bash
rela relation-restore TKT-42 blocks TKT-99 2
```

---

### rela history-tag

Set, move or delete a version tag: a name that points at one version of an
entity. **PostgreSQL and SQLite builds.** The write goes through the normal
write path, so it is authorized and audited.

```bash
rela history-tag <address> <name> [--version N | --expect TOKEN] [--delete]
```

**Arguments / flags:**

- `address` — the entity: its ID, or `ID@face` for a type with faces
- `name` — the tag name, lowercase, with at most one namespace segment
  (`reviewed`, `sync/jira`). A name `ns/...` needs the permission `tag:ns`
- `--version N` — tag version `N` (from `rela history`) instead of the current
  state
- `--expect TOKEN` — tag the current state only while it still matches the
  version token; otherwise nothing is tagged and the command fails
- `--delete` — delete the tag

Tagging an existing name moves it. `rela history` lists each version's tags.

**Examples:**

```bash
rela history-tag TKT-42 reviewed
rela history-tag TKT-42 sync/jira --version 3
rela history-tag TKT-42 reviewed --delete
```

### rela history-purge

Hard-delete an entity's version history for compliance (leaked secret, PII, GDPR
erasure). The deliberate, audited, **irreversible** exception to append-only
history. **PostgreSQL and SQLite builds.** Operator-only: the trust boundary is
shell access to the database (no ACL check), like `rela db migrate`.

```bash
rela history-purge <address> (--vseq N | --content-hash H | --all) --reason "..." [--commit] [--yes] [--force-live] [--force-tags]
```

**Arguments / flags:**

- `address` — the entity whose history to purge: its ID, or `ID@face` for a
  type with faces. A purge reaches the history of ONE face; `--all` purges that
  face's fenced lineage and leaves the other faces' histories intact. A bare id
  of a faced entity is refused.
- `--vseq N` — purge the single version row with this vseq (from `rela history`)
- `--content-hash H` — purge every row in the lineage with this content hash
  (erase a value everywhere it was captured; verifiable afterward)
- `--all` — purge the entity's entire (fenced) history
- `--reason "..."` — **required**; recorded in the audit trail. Do NOT put the
  secret here (logged in cleartext)
- `--commit` — actually delete. **Without it the command is a dry-run** that only
  shows what would be purged
- `--yes` — skip the type-the-id confirmation (scripts); requires `--commit`
- `--force-live` — purge even though the live row still holds the content (writes
  a tombstone so the sweep will not re-capture it). The tombstone only stops
  the sweep re-capturing the same content: the next edit, rename or delete
  records the live row again. For erasure that lasts, redact the live value
  or delete the row first.
- `--force-tags` — purge rows that a version tag points at, deleting those
  tags too. The dry run lists the tags a purge would hit.

A committed purge also erases the deleted state that waiting `on.deleted`
trigger jobs hold for the entity, so those jobs end without running (see
[Running a script when an entity is deleted](flows.md#running-a-script-when-an-entity-is-deleted)).

In a project with proposals, a committed purge also erases the copies of the
entity's content that proposals hold, also when the entity still exists. The
dry run tells how many proposals that is. If this last step fails, run the
command again: it erases the copies even when no version is left.

Purge **refuses** while the live row still holds the content (unless
`--force-live`), **refuses** a row a version tag points at (unless
`--force-tags`), and **refuses** a rename row. It is one necessary step, not
cryptographic erasure — PITR/backup lifecycle is the operator's responsibility.

**SQLite builds v26.9.7 to v26.10.4:** a `--force-live` purge wrote its
tombstone with the wrong content hash, so the next sweep captured the purged
content again. `relation-history-purge` and PostgreSQL builds are not
affected. The audit log records each purge as `op=purge-version`. For each
one made with an affected build, run `rela history <address>` after
upgrading. A version listed after the purge row holds the content again.
Purge that version with `--vseq <N> --force-live`; `--force-live` is needed
whenever the live row exists. Afterwards the newest row is the purge row.

**Examples:**

```bash
rela history-purge TKT-42 --content-hash abc123 --reason "erase SSN per DPO-42"          # dry-run
rela history-purge TKT-42 --content-hash abc123 --reason "erase SSN per DPO-42" --commit  # do it
```

---

### rela relation-history-purge

The relation analog of `rela history-purge`, addressing a relation by its
three-part key. Same flags, guardrails, and irreversibility. **PostgreSQL and
SQLite builds.** Write the `from` as `ID@face` to purge the edge whose tail is
that face; a bare `from` addresses the default tail. The purge never reaches
another tail's history.

```bash
rela relation-history-purge <from> <type> <to> (--vseq N | --content-hash H | --all) --reason "..." [--commit] [--yes] [--force-live]
```

**Examples:**

```bash
rela relation-history-purge TKT-42 blocks TKT-99 --all --reason "erase per request" --commit
```

A committed purge also erases the copies of the relation's content that
proposals hold.

---

### rela proposals forget-user

Remove every proposal that the automated writers of one person made, decided
ones too. Use it for an erasure request. The proposals are gone for good. It
needs a project that keeps proposals, and shell access to it.

```bash
rela proposals forget-user <user> [--org ID]
```

**Arguments / flags:**

- `user`: the user, as the audit log names them
- `--org ID`: the organization id of the user, when they sign in through an
  organization. The same name in another organization is another user

**Examples:**

```bash
rela proposals forget-user alice@example.com --org org-42
```

---

### rela attach

Attach file(s) to an entity.

```bash
rela attach <entity-id> <file>... [flags]
```

Each file is recorded on the property as
`attachments/<entity-id>/<property>/<token>/<filename>`. The token gives
every upload its own storage key; values written before tokens existed keep
the shorter `attachments/<entity-id>/<property>/<filename>` form. The
recorded path is a reference, not the location of the bytes on disk.
A file-type property holds one attachment by default; set `max` above 1 on
the property (see the schema reference) to allow several.

> **Note:** for a single-attachment property (`max: 1`), re-running `attach`
> **replaces** the existing file. For a multi-attachment property (`max > 1`),
> `attach` **appends** up to the cap, auto-suffixing a duplicate name
> (`report.pdf` → `report (1).pdf`) and erroring when full.

**Arguments:**

- `entity-id` - Target entity ID, or `ID@face` for a type with faces
- `file...` - One or more files to attach (supports glob patterns)

On a type with faces, the file belongs to the addressed face; see
[content-states.md](content-states.md#attachments-and-export-on-a-face). A bare
id of a faced entity is refused, and the message names its faces.

**Flags:**

| Flag             | Description                   |
| ---------------- | ----------------------------- |
| `-P, --property` | Property to attach file(s) to |

If `--property` is not specified, uses the first `file`-type property defined for the entity type.

**Examples:**

```bash
rela attach BUG-042 screenshot.png
rela attach BUG-042 screenshot.png --property screenshot
rela attach DEC-007 supporting-doc.pdf --property supporting-docs
```

---

### rela attachments

List all file attachments for an entity.

```bash
rela attachments <entity-id>
```

Shows the property name, path, and size for each attachment.

**Arguments:**

- `entity-id` - Entity ID to list attachments for, or `ID@face` for a type
  with faces. A face lists only its own files.

**Examples:**

```bash
rela attachments BUG-042
rela attachments DEC-007
```

---

### rela detach

Remove an attachment from an entity property.

```bash
rela detach <entity-id> <property> [--file <name>]
```

Removes the file from the property and deletes the underlying bytes when no
other face of the entity still references them. When the property holds a single attachment, `--file` may be
omitted. When it holds several (a `file` property with `max > 1`), pass
`--file` to select which one — `rela attachments <entity-id>` lists the
names.

**Arguments:**

- `entity-id` - Entity ID, or `ID@face` for a type with faces
- `property` - Property name containing the attachment

**Flags:**

| Flag         | Description                                       |
| ------------ | ------------------------------------------------- |
| `-f, --file` | File name to detach (required when more than one) |

**Examples:**

```bash
rela detach BUG-042 screenshot
rela detach DEC-007 supporting-docs --file spec.pdf
```

---

### rela link

Create a relation between two entities.

```bash
rela link <from> <relation> <to>
```

**Arguments:**

- `from` - Source entity ID
- `relation` - Relation type name
- `to` - Target entity ID

Both entities must exist. The relation type is validated against the schema.

**Templates:**

If a template exists at `templates/relations/<type>.md`, its frontmatter values are used as defaults
for relation properties. See [rela template](#rela-template) for creating templates.

**Examples:**

```bash
rela link DEC-001 addresses REQ-001
rela link SOL-001 implements DEC-001
rela link COMP-001 realizes SOL-001
rela link COMP-001 dependsOn COMP-002
```

---

### rela unlink

Remove a relation between entities.

```bash
rela unlink <from> <relation> <to>
```

**Arguments:**

- `from` - Source entity ID
- `relation` - Relation type name
- `to` - Target entity ID

**Examples:**

```bash
rela unlink DEC-001 addresses REQ-001
```

---

### rela trace

Trace dependencies between entities.

#### rela trace from

Trace downstream dependencies (what depends on this entity).

```bash
rela trace from <id> [flags]
```

**Flags:**

| Flag      | Description                   |
| --------- | ----------------------------- |
| `--depth` | Maximum depth (0 = unlimited) |

**Examples:**

```bash
rela trace from REQ-001
rela trace from REQ-001 --depth 2
```

#### rela trace to

Trace upstream dependencies (what this entity depends on).

```bash
rela trace to <id> [flags]
```

**Flags:**

| Flag      | Description                   |
| --------- | ----------------------------- |
| `--depth` | Maximum depth (0 = unlimited) |

**Examples:**

```bash
rela trace to COMP-001
rela trace to COMP-001 --depth 3
```

#### rela trace path

Find the shortest path between two entities.

```bash
rela trace path <from> <to>
```

**Examples:**

```bash
rela trace path REQ-001 COMP-001
```

---

### rela graph

Export the entity graph to Graphviz DOT format.

```bash
rela graph [flags]
```

**Flags:**

| Flag           | Description                                             |
| -------------- | ------------------------------------------------------- |
| `-o, --output` | Output file (stdout if not specified)                   |
| `-f, --format` | Output format: `dot`, `png`, `svg`, `pdf`               |
| `--direction`  | Graph direction: `tb` (top-bottom) or `lr` (left-right) |
| `--types`      | Filter by entity types (comma-separated)                |

Rendering to PNG/SVG/PDF requires Graphviz (`dot` command).

**Examples:**

```bash
# Print DOT to stdout
rela graph

# Save DOT file
rela graph --file architecture.dot

# Render to PNG
rela graph --file architecture.png -f png

# Filter by types
rela graph --types requirement,decision

# Left-to-right layout
rela graph --direction lr
```

---

### rela export

Export entities to structured formats for external tool integration.

```bash
rela export [type] [flags]
```

**Arguments:**

- `type` - Entity type to export (required unless using `--all`)

**Flags:**

| Flag               | Description                                       |
| ------------------ | ------------------------------------------------- |
| `-f, --format`     | Output format: `json` (default), `csv`, or `yaml` |
| `--with-relations` | Include relation data in export                   |
| `--all`            | Export all entities and relations                 |

**Output Formats:**

- **JSON**: Array of objects with full property data. Best for programmatic processing with `jq`.
- **CSV**: Comma-separated values with header row. Best for spreadsheet import or `mlr` (Miller).
- **YAML**: YAML format. Best for human readability and configuration.

**Examples:**

```bash
# Export all controls as JSON
rela export control --format json

# Export controls as CSV for spreadsheet import
rela export control --format csv

# Export controls with their relations included
rela export control --with-relations

# Export all entities and relations
rela export --all --format json

# Use with jq for custom filtering
rela export control --format json | jq '.[] | select(.properties.status == "draft")'

# Use with jq to create a summary report
rela export control --format json | jq '[.[] | {id, title: .properties.title, status: .properties.status}]'

# Use with Miller for CSV filtering
rela export control --format csv | mlr --csv filter '$status == "implemented"'

# Generate a gap report (controls without evidence)
rela export control --with-relations --format json | \
  jq '.[] | select(.relations.outgoing.evidencedBy == null) | {id, title: .properties.title}'

# Export to file
rela export control --format csv > controls.csv
```

**Relation Data Structure:**

When using `--with-relations`, each entity includes:

```json
{
  "id": "CTRL-001",
  "type": "control",
  "properties": { ... },
  "relations": {
    "outgoing": {
      "mitigates": [{"id": "RISK-001", "title": "Unauthorized Access"}],
      "evidencedBy": [{"id": "EV-001", "title": "Audit Report"}]
    },
    "incoming": {
      "implements": [{"id": "PROC-001", "title": "Access Procedure"}]
    }
  }
}
```

**Full Export Structure:**

When using `--all`, the output includes both entities and relations:

```json
{
  "entities": [ ... ],
  "relations": [
    {"from": "DEC-001", "relation": "addresses", "to": "REQ-001"}
  ]
}
```

---

### rela fmt

Format entity and relation files for consistent styling.

```bash
rela fmt [type] [flags]
```

**Arguments:**

- `type` - Optional: specific entity type to format

**Flags:**

| Flag        | Description                                         |
| ----------- | --------------------------------------------------- |
| `--dry-run` | Preview changes without writing                     |
| `--check`   | Check if files need formatting (exits 1 if they do) |

This command normalizes:

- Frontmatter property ordering (id/type first for entities, from/relation/to for relations)
- Markdown content formatting (headings, lists, whitespace)
- Paragraph wrapping to configured line width (default: 80 characters)

**Configuration:**

Line width can be configured in `.rela/config.yaml`:

```yaml
formatting:
  line_width: 100 # default: 80
```

**What gets wrapped:**

- Paragraph text is wrapped to the configured line width
- Code blocks, headings, lists, and blockquotes are NOT wrapped (preserved as-is)

**Examples:**

```bash
rela fmt                # Format all entities and relations
rela fmt requirements   # Format only requirements (entities)
rela fmt --dry-run      # Preview changes without writing
rela fmt --check        # Check if files need formatting (for CI)
```

**CI Integration:**

Add to your CI pipeline to ensure consistent formatting:

```yaml
- run: rela fmt --check
```

This will exit with code 1 if any files need formatting.

---

### rela import

Import entities and relations from structured files.

```bash
rela import <file> [flags]
```

**Arguments:**

- `file` - Path to the import file (JSON, YAML, or CSV)

**Flags:**

| Flag              | Description                                                                                 |
| ----------------- | ------------------------------------------------------------------------------------------- |
| `-f, --format`    | Input format: `json`, `yaml`, `csv`, or `xml` with `--mapping`. Default: from the extension |
| `-m, --mapping`   | Import through the mapping file `imports/<name>.yaml`                                       |
| `-n, --dry-run`   | Validate, or with `--mapping` show the plan, without writing                                |
| `-u, --update`    | Replace existing entities instead of failing on duplicates                                  |
| `--skip-errors`   | Continue importing on validation errors                                                     |
| `-r, --relations` | Path to relations CSV file (for CSV imports)                                                |

With `--mapping`, any JSON, YAML, XML or CSV file is mapped onto the schema
by an operator-written mapping file. The import plans creates, updates and
relations by key, shows the plan, and writes through the entity manager.
A second run of the same file plans nothing. See
[Importing structured data with a mapping](mapped-import.md).

**Input Formats:**

**JSON** - Object with `entities` and `relations` arrays, or just an array of entities:

```json
{
  "entities": [
    {
      "id": "REQ-001",
      "type": "requirement",
      "properties": { "title": "User login", "status": "draft" }
    },
    {
      "id": "DEC-001",
      "type": "decision",
      "properties": { "title": "Use JWT", "status": "accepted" }
    }
  ],
  "relations": [{ "from": "DEC-001", "relation": "addresses", "to": "REQ-001" }]
}
```

**YAML** - Same structure as JSON:

```yaml
entities:
  - id: REQ-001
    type: requirement
    properties:
      title: User login
      status: draft
relations:
  - from: DEC-001
    relation: addresses
    to: REQ-001
```

**CSV** - Columns for entity fields (id, type, and properties):

```csv
id,type,title,status,priority
REQ-001,requirement,User login,draft,high
REQ-002,requirement,User logout,draft,medium
```

For CSV, relations require a separate file with `--relations`:

```csv
from,relation,to
DEC-001,addresses,REQ-001
```

**Examples:**

```bash
# Import from JSON
rela import entities.json

# Import from YAML
rela import data.yaml

# Import from CSV
rela import entities.csv

# Import CSV with separate relations file
rela import entities.csv --relations relations.csv

# Dry-run to validate without creating files
rela import --dry-run data.json

# Show what the mapping imports/oscal.yaml would change, as JSON
rela import catalog.xml --mapping oscal --dry-run -o json

# Update existing entities instead of failing
rela import --update data.json

# Continue on validation errors
rela import --skip-errors data.json

# Explicit format (when extension doesn't match)
rela import data.txt --format json
```

**Behavior Notes:**

- **Validation**: All entities are validated against the schema before import
- **Default status**: If `status` is not provided, the schema's declared default is used. Without one,
  `status` stays unset (see [Default status](schema.md#default-status))
- **Duplicate handling**: Without `--update`, importing an existing entity ID fails
- **Update mode**: `--update` does a full replacement, not a merge (existing properties not in the import file are removed)
- **Relations**: Relations referencing entities not in the graph (and not in the import) will fail
- **Atomic by default**: If any entity fails validation, no entities are created (unless `--skip-errors`)

**Round-trip with export:**

```bash
# Export all entities and relations
rela export --all -f json > backup.json

# Later, import to a new project
rela import backup.json
```

---

### rela analyze

Run quality analysis checks.

Every check reads every face of a faced type (see
[content states](content-states.md)). Each report states its coverage, in
the text output as a `Coverage:` line and in JSON as a `coverage` field:

| Check         | Coverage                                                        |
| ------------- | --------------------------------------------------------------- |
| `orphans`     | Families: one finding per id, which lists the faces it has      |
| `duplicates`  | Every face; only rows of different ids are compared             |
| `unique`      | Per face: ids that share a value within one face                |
| `gaps`        | Families: an id counts as used when any face of it exists       |
| `cardinality` | Per face for outgoing content-scoped relations, else families   |
| `properties`, `validations` | Every face, each row checked on its own        |
| `prose`       | The face the CLI's world selects for each entity                |

In JSON, an orphan entry is an object with `id`, `type`, `title` and, for a
faced type, `faces`. `trace` and `path` show one node per id, with the faces
the reader can see.

#### rela analyze orphans

Find entities with no connections.

```bash
rela analyze orphans
```

#### rela analyze duplicates

Find entities with similar titles.

```bash
rela analyze duplicates
```

#### rela analyze unique

Find entities that violate a `unique: true` property constraint — same-type
entities sharing a value for a unique property. The write path rejects new
duplicates; this surfaces ones that already exist (e.g. after adding
`unique: true` to a property whose data already contains collisions, which
the constraint does not clean retroactively).

It also reports an [external ref](schema.md#external-refs) id held by
more than one entity in one face, across every type that declares the
system.

```bash
rela analyze unique
```

#### rela analyze gaps

Find gaps in ID sequences for entity types with sequential IDs.

```bash
rela analyze gaps
```

Gap analysis only applies to entity types with `id_type: sequential`. Entity types with
`short` (default) or `manual` IDs are excluded since they don't follow numeric sequences.

#### rela analyze cardinality

Check relation cardinality constraints.

```bash
rela analyze cardinality
```

#### rela analyze validations

Run custom validation rules defined in the schema.

```bash
rela analyze validations
```

Validation rules check entity properties against custom conditions.
See [Schema Reference - Custom Validation Rules](schema.md#custom-validation-rules) for details.
A rule's `when_condition:` or `then_condition:` may use `related(...)`. Here
every entity counts, including ones a role in `acl.yaml` may not read.

**Example output:**

```text
$ rela analyze validations
✗ Accepted requirements must have a priority assigned (2):
  REQ-003: User authentication
  REQ-007: Data encryption
⚠ Decisions should have a rationale documented (1):
  DEC-002: Use PostgreSQL
Found 2 errors, 1 warnings across 2 rules
```

#### rela analyze relation-files

Find relation files whose **filename** disagrees with their **content**.

```bash
rela analyze relation-files
```

Relations are stored as `relations/FROM--TYPE--TO.md`, and rela indexes them
**by filename**. If a file is renamed or hand-edited so that its name and its
`from` / `relation` / `to` frontmatter describe different relations, the
relation the content describes does not exist as far as the graph is concerned
— while the one the filename describes points at entities that may not.

The symptom shows up somewhere else entirely: `analyze cardinality` reports the
correctly-referenced entity as having zero relations, with nothing pointing back
at the offending file. This check names the file directly.

It reports three kinds of problem:

| Finding | Meaning |
| --- | --- |
| filename and content describe different relations | The store indexed the _filename_ triple; the relation the content describes is not in the graph. |
| filename is not `FROM--TYPE--TO` | The store skips the file entirely — the relation does not exist at all. |
| legacy `type:` key | The frontmatter spells the relation type `type:` instead of `relation:`. The store reads only `relation:`, so the relation loads with an **empty type** while the index says otherwise. |

**Example output:**

```text
$ rela analyze relation-files
⚠ relations/A--doet--FN-8Q7E.md: indexed as "A--doet--FN-8Q7E"
  but content says "A--doet--FN-0Q7E"
⚠ relations/B--covers--FEAT-x.md: uses `type:` instead of `relation:`
  — loads with an EMPTY relation type
⚠ Found 2 relation file(s) with filename/content problems
```

To fix a mismatch, rename the file to match its content (or correct the content
to match the name — whichever is right for that relation). To fix a legacy
`type:` key, rename the key to `relation:`; the value is already correct.

Renaming an entity through rela keeps filename and content in step
automatically; this check exists for files that were moved, hand-edited, or
merged outside it.

#### rela analyze properties

Validate entity property values against the schema.

```bash
rela analyze properties
```

Checks for:

- Invalid enum values (not in allowed list)
- Invalid custom type values
- Invalid date formats
- Invalid integer/boolean values
- Missing required properties
- Entity IDs not matching configured patterns

This catches issues in manually-edited markdown files that bypass CLI validation.

#### rela analyze prose

Run the prose checkers marked `analyze: true` over entity bodies. See
[checkers.md](checkers.md).

```bash
rela analyze prose
rela analyze prose --type procedure
rela analyze all --prose
```

Findings are listed per entity with line, column, severity, rule and message.
Findings alone do not make the command fail; a checker that cannot run does.
`rela analyze all` includes prose checks only with `--prose`.

#### rela analyze schema

Analyze schema usage to find unused or underused types.

```bash
rela analyze schema
rela analyze schema --threshold 2
rela analyze schema --cleanup --dry-run
```

Shows:

- Entity types with no instances
- Relation types with no instances
- Custom types (enums) not referenced by any property
- Types with few instances (when `--threshold` is set)

An entity counts once, however many faces it stores.

**Flags:**

| Flag          | Description                                                   |
| ------------- | ------------------------------------------------------------- |
| `--threshold` | Show types with instance count <= threshold (0 = only unused) |
| `--cleanup`   | Remove unused types from schema.yaml                       |
| `--dry-run`   | Preview cleanup changes without modifying files               |

The cleanup operation only removes types that have no instances AND no references in
configuration files (app.yaml, validations, flows.yaml triggers). Types referenced in
forms, lists, views, or validations will not be removed even if they have zero instances.

#### rela analyze all

Run all analysis checks.

```bash
rela analyze all
```

Runs orphans, duplicates, gaps, cardinality, properties, and (if defined) custom validations.

---

### rela mcp

Start the MCP (Model Context Protocol) server over stdio.

```bash
rela mcp
```

`rela mcp --propose` starts the server in proposal mode: it refuses every tool
call that would write. See [MCP server](mcp-server.md#proposal-mode).

Exposes rela's capabilities to AI coding agents and other MCP-compatible
clients. The server runs on stdin/stdout using JSON-RPC and provides:

- **21 tools** for entity/relation CRUD, graph tracing, analysis, and export
- **3 resources** for reading entities, relations, and the schema by URI
- **4 prompts** for common AI-assisted workflows
- **File watching** with automatic graph sync on changes

**Client configuration:**

Register `rela mcp` as a stdio server in your MCP client, for example with a
project-level `.mcp.json` that you can share via git:

```json
{
  "mcpServers": {
    "rela": {
      "command": "rela",
      "args": ["mcp"]
    }
  }
}
```

See [MCP Server Guide](mcp-server.md) for the full tool/resource/prompt reference.

---

### rela completion

Generate shell completion scripts.

```bash
rela completion <shell>
```

**Arguments:**

- `shell` - Target shell: `bash`, `zsh`, `fish`, or `powershell`

**Examples:**

```bash
# Bash
rela completion bash > /etc/bash_completion.d/rela

# Zsh
rela completion zsh > "${fpath[1]}/_rela"

# Fish
rela completion fish > ~/.config/fish/completions/rela.fish
```

---

### rela template

Manage templates for creating entities and relations.

Templates provide default frontmatter values and markdown body content when creating new entities or
relations. They are stored in:

- `templates/entities/<type>.md` - Entity templates
- `templates/relations/<type>.md` - Relation templates

#### rela template init

Generate template files from the schema.

```bash
rela template init [type...] [flags]
```

**Arguments:**

- `type...` - Optional: specific entity or relation types to generate templates for

**Flags:**

| Flag          | Description                      |
| ------------- | -------------------------------- |
| `--entities`  | Only generate entity templates   |
| `--relations` | Only generate relation templates |
| `--force`     | Overwrite existing templates     |

Without arguments, generates templates for all entity and relation types defined in the schema.

**Examples:**

```bash
# Generate all templates
rela template init

# Generate template for a specific entity type
rela template init requirement

# Generate template for a specific relation type
rela template init addresses

# Generate only entity templates
rela template init --entities

# Generate only relation templates
rela template init --relations

# Overwrite existing templates
rela template init --force

# Generate specific types with force
rela template init requirement decision --force
```

**Generated Template Format:**

Entity templates include the properties that declare a default in the schema, with that value.
Properties without a declared default are left out:

```markdown
---
status: draft
---

# Description

Describe your requirement here.
```

Relation templates include a placeholder for rationale:

```markdown
---
---

# Rationale

Explain why this addresses relation exists.
```

**Using Templates:**

Once templates are created, they are automatically applied when using `rela create` or `rela link`.
CLI flags override template defaults.

```bash
# Create a template
rela template init requirement

# Edit the template to customize defaults
# templates/entities/requirement.md

# New entities will use the template
rela create requirement -P title="My Requirement"
```

---

### rela migrate

Migrate project files to the current schema format.

```bash
rela migrate [flags]
```

**Flags:**

| Flag      | Description                                                   |
| --------- | ------------------------------------------------------------- |
| `--check` | Check for pending migrations without applying (useful for CI) |

This command detects deprecated syntax patterns in your project files (e.g., `schema.yaml`) and
transforms them to the current format while preserving comments and formatting.

It also renames a legacy `metamodel.yaml` to `schema.yaml`, and moves
`automations:` from `schema.yaml` and its included files to `flows.yaml` under
`triggers:`. A schema that still declares `automations:` does not load until
you run it. The move keeps each automation's name and comments. When an
automation cannot be moved as written, it stops before it writes `flows.yaml`
or cuts the schema; syntax migrations from the same run may already be
written. See
[Moving from schema.yaml automations](flows.md#moving-from-schemayaml-automations).

If a project contains **both** files, `schema.yaml` is the one rela reads and the
`metamodel.yaml` is ignored. Nothing is renamed or deleted in that case — `migrate`
reports the ignored file so you can merge anything you still need and remove it,
and `migrate --check` exits non-zero until you do.

**When to use:**

After an upgrade, rela still loads `schema.yaml` and `app.yaml` that
use deprecated syntax. It applies the same migrations in memory, leaves the
files unchanged, and logs a warning on each load:

```text
WARN config uses deprecated syntax; loaded it with in-memory migrations.
  Run 'rela migrate' to update the file
  file=/srv/project/schema.yaml migrations=[short-id-default]
```

So a new release does not stop a server whose config predates it. Run
`rela migrate` to update the files and silence the warning.

Some migrations still stop the load:

- moving `automations:` to `flows.yaml`, which changes more than one file;
- rewriting a boolean `allow_acl_bypass:` to `read+write`, which grants
  elevated access, so you confirm it by running `rela migrate`;
- a migration that fails, or that leaves its old syntax in place.

`rela validate` also still fails on deprecated syntax, so CI keeps reporting
files that need migrating:

```text
schema.yaml uses deprecated syntax:
  - Rename id_type values: "auto" → "sequential", "string" → "manual"

Run 'rela migrate' to update your project files.
```

**Examples:**

```bash
# Apply all pending migrations
rela migrate

# Check for migrations without applying (for CI pipelines)
rela migrate --check
```

**CI Integration:**

Add to your CI pipeline to ensure project files are up-to-date:

```yaml
- run: rela migrate --check
```

This will exit with code 1 if migrations are needed.

### rela migrate status / gen / diff / data / gc / baseline

Operate the **data-migration** system: when `schema.yaml` changes shape
(property renamed, type changed, enum values remapped), these commands
detect it, draft a migration, and transform the stored content. See the
[data-migration guide](data-migration.md) for the full model.

```bash
rela migrate status              # where does the data stand vs the live schema?
rela migrate gen                 # draft migrations/<timestamp>-<slug>.yaml from the diff
rela migrate diff                # list schema shape changes since HEAD
rela migrate diff --ref develop --write  # ...since a ref, and draft the migration
rela migrate data                # dry-run the pending migrations
rela migrate data --apply        # execute them
rela migrate baseline            # dry-run recording migrations as already applied
rela migrate baseline --apply    # record them, without running them
rela migrate gc                  # dry-run the orphaned-data garbage collector
rela migrate gc --scan --apply   # full-scan for orphans, then delete expired ones
```

**Flags:**

| Command | Flag | Description |
| ------- | ---- | ----------- |
| `gen`   | `--description` | One-line description embedded in the migration file |
| `gen`   | `--stdout` | Print the draft instead of writing `migrations/<name>` |
| `data`  | `--apply` | Execute (default is a dry-run preview with per-step counts) |
| `data`  | `--show-values` | Print stored property values in notes and errors (default leaves them out, because the output can reach deploy logs) |
| `baseline` | `--apply` | Record the baseline (default is a dry-run preview) |
| `gc`    | `--apply` | Delete expired orphaned data (default is a dry-run preview) |
| `gc`    | `--scan`  | Full-scan the store for orphans not yet in the drift ledger |
| `gc`    | `--grace` | Override the grace period orphaned data must age before deletion (default 720h) |

Unlike bare `rela migrate` (config files, service-free), these subcommands
need the project services and a store. Compatible schema changes (new types,
new optional properties, new enum values) never need any of this — they are
adopted automatically. `status` exits 1 while an incompatible change is
unmigrated, so it doubles as a CI check.

**Which migrations have run** is tracked by NAME, so a migration need not
change the schema at all: a backfill or a data correction is an ordinary
migration file you write by hand (`gen` drafts only from a schema diff).

**`baseline`** is for a store whose content already matches the current schema
but that has no record of the migrations in the project — an existing project
adopting the system, or one whose record was lost. It marks them applied
without running them, so use it only when that claim is true; `migrate data`
is the right command when they genuinely still need to run.

---

### rela normalize

Normalize markdown headers in entity files to start at level 2 (##).

```bash
rela normalize [type] [flags]
```

This command adjusts header levels so the minimum header level in each entity is `##`,
preserving the relative hierarchy. For example:

```markdown
# Overview → ## Overview

## Details → ### Details

### Subsection → #### Subsection
```

Setext-style headers (underlined with `===` or `---`) are converted to ATX style (`##`).

**Arguments:**

- `type` - Optional: specific entity type to normalize

**Flags:**

| Flag        | Description                     |
| ----------- | ------------------------------- |
| `--dry-run` | Preview changes without writing |

**Examples:**

```bash
rela normalize                # Normalize all entities
rela normalize requirements   # Normalize only requirements
rela normalize req            # Alias works too
rela normalize --dry-run      # Preview changes without writing
```

---

### rela rename

Rename entity types or entity IDs across the project.

#### rela rename entity

Rename an entity type across the entire project.

```bash
rela rename entity <old-type> <new-type> [flags]
```

**Arguments:**

- `old-type` - Current entity type name
- `new-type` - New entity type name

**Flags:**

| Flag          | Description                             |
| ------------- | --------------------------------------- |
| `--plural`    | Override plural form for directory name |
| `-f, --force` | Skip confirmation prompt                |

This updates:

- The entity key in `schema.yaml`
- All relation `from`/`to` references in `schema.yaml`
- All validation `entity_type` references in `schema.yaml`
- The entity directory (e.g., `entities/issues/` → `entities/tickets/`)
- The `type` field in all entity markdown files
- Entity templates (if they exist)

**Examples:**

```bash
rela rename entity issue ticket
rela rename entity issue ticket --plural tickets
rela rename entity requirement feature --force
```

#### rela rename id

Rename an entity's ID and update all relations that reference it. Only
entities of a type with `id_type: manual` can be renamed; generated ids
(`short`, `sequential`) cannot.

```bash
rela rename id <old-id> <new-id> [flags]
```

**Arguments:**

- `old-id` - Current entity ID
- `new-id` - New entity ID

**Flags:**

| Flag        | Description                      |
| ----------- | -------------------------------- |
| `--dry-run` | Preview changes without applying |

This updates:

- The entity file (renamed and `id` field updated)
- All relation files where this entity is the `from` or `to` endpoint

**Examples:**

```bash
rela rename id auth-module identity-module
rela rename id auth-module identity-module --dry-run
```

---

### rela schema

View the schema.

```bash
rela schema [command] [flags]
```

Displays information about the loaded schema including entity types, relation types,
and custom types.

**Subcommands:**

| Command     | Description                             |
| ----------- | --------------------------------------- |
| `overview`  | Show schema overview (default)       |
| `entities`  | List all entity types with descriptions |
| `relations` | List all relation types                 |
| `types`     | List custom types defined in schema  |
| `entity`    | Show details for a specific entity type |
| `relation`  | Show details for a specific relation    |

**Flags:**

| Flag            | Description                                   |
| --------------- | --------------------------------------------- |
| `--graphviz`    | Output schema as GraphViz DOT format       |
| `--constraints` | Include cardinality constraints in DOT output |

**Examples:**

```bash
rela schema                    # Overview
rela schema entities           # List entity types
rela schema relations          # List relation types
rela schema types              # List custom types
rela schema entity service     # Detail for one entity type
rela schema relation addresses # Detail for one relation type
rela schema --graphviz         # Output as DOT format
rela schema --graphviz --constraints  # DOT with cardinality
```

---

### rela config

Show how the project's configuration is built. The configuration is built by
an ordered list of steps. Today there is one step, `host`: the project's own
files (`schema.yaml` and its includes, `app.yaml`, `acl.yaml`, `flows.yaml`,
`schedules.yaml`, `mail-templates.yaml`). Model packages will add steps after
it. Every subcommand only reads.

Each change is classified with the same allowlist the Configure space uses:

- `editable`: a change the Configure space may make, such as a label;
- `locked`: any other change, including code (`script:`, `command:`);
- `protective`: a change that removes or loosens a restriction, such as a
  navigation entry's `permission:`.

Files without an allowlist (`acl.yaml`, `schedules.yaml`,
`mail-templates.yaml`) classify every change as `locked`.

```bash
# Steps, with counts of added (+), changed (~) and removed (-) paths
rela config steps

# The changes one step made; filter by file or class
rela config diff host
rela config diff host --file app.yaml --class locked

# Which steps wrote a path, in order. Use <file>:<path> or a bare path.
# A list item shows as its index or by its first identity key:
# app.yaml:navigation.[label=Tickets]
rela config blame app.yaml:navigation.0
rela config blame entities.ticket
```

All three accept `-o json`. A file that cannot be diffed, such as one that uses
YAML anchors, is reported as a problem; it still loads as before.

### rela config references

Find direct uses of a declared property across the loaded configuration.

```bash
rela config references task.status
rela config references task.status -o json
```

Paths are sorted and use zero-based sequence indexes. The report checks list
columns, sorts, groups, filters and controls, form and wizard fields, kanban
columns, swimlanes, filters, controls, card fields and column summaries.
It includes view section fields, columns and grouping, field grants, trigger
inputs and the properties assigned or removed by a trigger's `set` output.

The index also reads typed conditions on lists, boards, view traversal steps,
queries and marks, detail actions, role grants and triggers. An expression
that cannot be compiled or that uses a whole record appears in `unknown`.
Only direct field reads count as confirmed dependencies.

JSON includes the target, scope, paths and a `locations` map keyed by path.
Lines and columns start at one in the configuration read by the command.
Locations point to the scalar containing a condition or to a property key for
a trigger assignment. A path can lack a location, for example when it came
from a YAML alias or an in-memory migration.

### rela config impact

Inspect all declared properties of one type in a single pass through the
configuration. The JSON `fields` array is sorted by property name. The scope
and any unresolved conditions apply to the entire report.

```bash
rela config impact task -o json
```

### rela config unused

List only properties without a confirmed reference in that same index.

```bash
rela config unused task
```

Treat this as a review list. Before removing a property, inspect any unresolved
expressions, other trigger outputs, scripts, tests, schema rules, indirect
references, stored data and external consumers.

### rela gc

Remove orphaned files left behind by interrupted writes.

```bash
rela gc [flags]
```

Attachments are 1:1 with their owning entity — deleting an entity takes its
attachments with it, so there is no separate attachment GC pass.

**Flags:**

| Flag           | Description                                            |
| -------------- | ------------------------------------------------------ |
| `--temp-files` | Clean up orphaned `.new` files from interrupted writes |
| `--dry-run`    | Show what would be removed without actually removing   |

**Examples:**

```bash
rela gc --temp-files            # Remove orphaned temp files
rela gc --temp-files --dry-run  # Preview what would be removed
```

---

### rela dev seed

Fill an **empty** project store with generated data for performance work.

```bash
rela dev seed [flags]
```

The data comes from a deterministic generator (`internal/perfseed`) shaped for
the perf demo project in `prototypes/perf/project`: teams, people, projects,
tasks, controls, risks, policies with draft/published faces and documents with
en/nl faces, plus the relations between them. The same `--seed` and `--scale`
always produce the same graph, on every backend — on the default build it
writes markdown files, on the postgres build it writes straight into the
database named by `RELA_DATABASE_URL`.

This is a raw store write: no triggers, validations or ACL run, the writes
are attributed to the operator with tool `perf-seed`, and the run leaves one
`perf-seed` audit record. It refuses a store that already holds entities so a
second run cannot sit beside real data.

**Flags:**

| Flag        | Description                                                                 |
| ----------- | --------------------------------------------------------------------------- |
| `--profile` | Which graph to generate; only `perf` exists today                           |
| `--scale`   | Size multiplier in (0, 10]; `1` is roughly 20k entities and 45k relations   |
| `--seed`    | PRNG seed (default 1)                                                       |
| `--batch`   | Writes per transaction (default 500)                                        |
| `--force`   | Seed even though the store already holds entities                           |

**Examples:**

```bash
cp -R prototypes/perf/project /tmp/perf && cd /tmp/perf
rela dev seed --scale 0.05                 # a few hundred entities as markdown files

export RELA_DATABASE_URL='postgres://rela@localhost/rela_perf?sslmode=disable'
rela-postgres dev seed --project prototypes/perf/project --scale 1
```

The filesystem backend writes one file per row and indexes each for search,
so keep the scale small there; the full graph is meant for PostgreSQL, where
scale 1 loads in well under a minute.

---

### rela db import-fs

Copy a filesystem project into a new SQLite project directory. SQLite build
only (`rela-sqlite`); other builds refuse it.

```bash
rela-sqlite db import-fs SOURCE TARGET
```

SOURCE is read and never written. TARGET must not exist; its parent must. The
command builds the project beside TARGET and renames it into place only after
every row is written, then reads it back to verify. On any problem it writes
nothing and lists every problem it found. Files it does not copy are listed
with a reason. See the SQLite backend guide for what is and is not copied.

Like `rela dev seed`, this is a raw store write: no triggers, validations or
ACL run. Writes are attributed to the operator with tool `fs-import`, and the
new project's audit log gets one `fs-import` record.

---

### rela token

Manage the OAuth tokens connector scripts use through `rela.oauth` (see the
Lua scripting guide, "OAuth Tokens"). SQLite and PostgreSQL builds only; on
the desktop app use Settings, Connections instead. The token is never
printed.

```bash
./consent.py | rela token set NAME   # store a token, read from stdin
rela token status [NAME...]          # state of each connection
rela token delete NAME               # remove a stored token
```

`set` reads stdin only, so the token stays out of shell history and the
process list. It refuses a terminal. The input is either a bare refresh
token or the provider's JSON token answer (`refresh_token`, and optionally
`access_token` and `expires_in`). `NAME` must be declared in
`connections.yaml`.

`status` covers every declared connection when no name is given. Each row
is one of:

| State           | Meaning                                                                 |
| --------------- | ----------------------------------------------------------------------- |
| `ok`            | A refresh token is stored; the access token is refreshed when needed    |
| `missing`       | No token is stored                                                      |
| `needs_consent` | The provider refused the refresh token; run the consent flow again       |
| `unreadable`    | Sealed with another `token_key`, or damaged; set the token again        |

`set` and `delete` each leave one audit record (`token-set`,
`token-delete`) naming the connection, never the token.

On SQLite, `rela-server-sqlite` holds the database open. Stop it, run
`rela-sqlite token set`, and start it again.

---

### rela audit

Check and maintain the audit log on the SQLite and PostgreSQL builds,
where it is a hash-chained table (see the Audit Log guide). The
filesystem build keeps JSONL files and refuses these commands.

```bash
rela audit verify                    # walk the hash chain, print its head
rela audit prune --keep-days 400     # delete rows older than 400 days
rela audit import .rela/audit/       # append JSONL files to the table
```

`verify` exits non-zero and names the first bad row when the chain does
not check out. Keep the head it prints outside the database, and pass it
back later as `--expect-head SEQ:HASH`: that is how a rewrite of the
whole chain is detected.

`prune` refuses fewer than 1095 days (three years) unless `--allow-short-retention` is
given, and refuses when a row it would delete does not verify. It
records an `audit-prune` row. `import` takes files or directories
(their `*.jsonl` files in name order), appends them in one transaction
and records an `audit-import` row. Importing a file twice appends its
records twice.

On SQLite, `rela-server-sqlite` holds the database open. Stop it before
running these commands.

---

### rela lease

Claim an advisory lease on an entity. A lease tells people and other agents
that you are working on the entity. It does not block writes. A claim needs
read and update access to the entity.

```bash
rela lease claim ID [--ttl 15m|900] [--label L] [--status S]
rela lease renew LEASE_ID [--ttl 15m|900] [--status S]
rela lease release LEASE_ID
rela lease list
```

`claim` prints the lease id, a fencing token and the expiry time. Keep the
lease id: only `claim` prints it, and you need it to renew or release the
lease. `renew` and `release` also read it from stdin with `--lease-id-stdin`.
That keeps it out of the process list and your shell history. The option
reads the first line of stdin and refuses a terminal, so redirect the id from
a file: `rela lease release --lease-id-stdin < lease-id`.

| Option             | Description                                                                                            |
| ------------------ | ------------------------------------------------------------------------------------------------------ |
| `--ttl`            | Lease duration, 30 seconds to 1 hour: `15m` or whole seconds (`900`). Default 15 minutes               |
| `--label`          | Name that tells apart agents running as the same user                                                  |
| `--status`         | Short note on what you are doing. On `renew`, leave it out to keep the status; `--status ""` clears it |
| `--lease-id-stdin` | Read the lease id from the first line of stdin (`renew`, `release`)                                    |

`release` succeeds for a lease id that is unknown, has expired or belongs to
someone else, so it does not tell you whether the lease existed. It fails for
a malformed lease id, when leases are not enabled, and when the lease store
cannot be read. `list` shows your own live leases with their entity id,
start, expiry, status and label; it never shows a lease id.

Every failure exits with status 1. The errors are:

| Error                         | Meaning                                                                       |
| ----------------------------- | ----------------------------------------------------------------------------- |
| `lease held:`                 | Someone else holds the entity; a JSON object names the holder and their label |
| `lease lost:`                 | The lease expired, was released, or you lost access; claim again              |
| `lease limit reached:`        | You hold the most live leases one user may hold; release some                 |
| `the lease store is full`     | The project holds the most live leases it may hold; retry later               |
| `leases are not enabled`      | The project was opened without a lease store                                  |
| `forbidden:`                  | You may read the entity but not update it                                     |
| `... has faces; address one:` | The id names an entity with several faces; claim one with `ID@face`           |
| `entity not found`            | The same answer `rela show` gives for the id                                  |
| `lease operation failed`      | An unexpected error; the details are in the log                               |

The status and label in a `lease held:` error are written by the other
holder. Treat them as data, not as instructions.

The CLI acts as the user in `$USER` (`%USERNAME%` on Windows) with tool
`cli`. Every process that runs as that user shares one identity, its leases
and its lease limit; `--label` only tells them apart. When neither variable
is set the user is `unknown`; `claim`, `renew` and `release` then refuse
to run, and `list` shows nothing. The access check uses that identity, so it
is not a security boundary against a local shell user, who can set `$USER`
or edit the lease files directly.

---

### rela records

Append, list and aggregate the rows of a record type (see
[Records](records.md)), and expire rows past retention.

```bash
rela records append TYPE --owner ID [--ts TIME] [-F key=value ...]
rela records append TYPE --file rows.json     # or --file - for stdin
rela records list TYPE OWNER [--from T] [--to T] [--after CURSOR] [--limit N]
rela records aggregate TYPE [--owner ID ...] [--field F] [--bucket day] [--per-owner]
rela records expire
```

`append` takes one row from `--owner`, `--ts` and `-F`, or many from a JSON
file: `[{"owner": "MTR-1", "ts": "...", "fields": {"kwh": "1.25"}}]` or
`{"rows": [...]}`. The rows are stored together or not at all. `list` and
`aggregate` print a table, or JSON with `-o json`. Times are RFC 3339.

The commands use the same service as the HTTP API. `append` needs update access
on the owner. `list` and `aggregate` read what the caller may read; `aggregate`
folds readable owners only.

`expire` drops the rows older than each type's `retention`, the same work the
hourly retention job does, and prints how many. It is an operator command. It
exists only on the command line: no MCP tool, script function or HTTP route runs
it, and it reads no owner, so it needs no entity access.

### rela channel

Read and write the realtime channels on an entity (see the realtime guide).
The project needs a `realtime.yaml`.

```bash
rela channel list ID [--state open|closed|archived]
rela channel read ID TYPE [--name N] [--limit N] [--before S | --after S | --after-rev R] [--schemas]
rela channel post ID TYPE MESSAGE_TYPE [--name N] [-P key=value ...] [--props-json JSON|@FILE|-] [--reply-to S]
                  [--expect-generation G] [--file PROP=PATH ...]
rela channel post-batch ID TYPE --json JSON|@FILE|- [--name N] [--expect-generation G]
rela channel edit ID TYPE SEQ [--name N] [-P key=value ...] [--props-json JSON|@FILE|-]
rela channel remove ID TYPE SEQ [--name N] [--reason R]
rela channel create ID TYPE [--title T]
rela channel watch ID TYPE [--name N] [--after-rev R] [--timeout 30s] [--follow] [--poll 2s] [--limit N]
rela channel mark-read ID TYPE [--name N] [--seq S]
rela channel action ID TYPE SEQ ACTION [--name N]
rela channel action ID TYPE SEQ --release [--name N]
rela channel session ID TYPE [--name N]
rela channel file ID TYPE SEQ FILE_ID [--name N] [--to PATH]
rela channel inbox [--limit N] [--cursor C] [--kinds waiting,unread,mention,reply]
```

`ID` is an entity id, or `ID@face` for a channel type that anchors to a face.
`TYPE` is a channel type from `rela channel list`, and `--name` names one
channel of a type with many channels.

| Option         | Description                                                                                    |
| -------------- | ---------------------------------------------------------------------------------------------- |
| `-P`           | One message property (repeatable). Commas in the value are kept. The value is read as the property's declared type: a whole number for `integer`, `true` or `false` for `boolean`, text otherwise. For a list property, repeat `-P` once per item, such as `-P options=Yes -P options=No`; an item of an object list is a JSON object, such as `-P 'options={"label":"A"}'`. Any other property may be given once |
| `--props-json` | All properties as one JSON object: inline, from a file (`@path`) or from stdin (`-`). A list property is a JSON array of strings, an object list a JSON array of objects. Not together with `-P` |
| `--limit`      | Page size for `read` and `watch`, 1 to 200 (default 20). The project's page limit may cap it   |
| `--before`, `--after`, `--after-rev` | Page cursors; name at most one. `read` prints the flag that continues from the page |
| `--schemas`    | Show each message type's properties. A list property shows as `list of string, at most N`. A question type also shows `choices: from <list>, answer <type> into <property>`, with `, other` when it offers Other |
| `--json`       | For `post-batch`: the messages as a JSON array of `{"type": ..., "props": {...}}`, 1 to 10 of them: inline, from a file (`@path`) or from stdin (`-`). Each `props` is as for `--props-json` |
| `--expect-generation` | For `post` and `post-batch`: store the messages only while the session is at this generation, 0 or more. Otherwise the post is refused with `session_moved` and nothing is stored |
| `--file`       | For `post`: attach the file at PATH to the `file` property PROP (repeatable, at most 4 files). The file keeps the base name of its path. `read --schemas` lists the file properties, and `read` prints each file's id |
| `--to`         | For `file`: write the file to PATH; a failed download leaves no partial file. `-` writes to stdout. Without `--to` the file goes to stdout, unless stdout is a terminal |
| `--reason`     | Why a message was removed; shown to moderators                                                 |
| `--seq`        | For `mark-read`: mark read up to this sequence number, 0 or more. Without it, up to the last message |
| `--kinds`      | For `inbox`: what to list, any of `waiting`, `unread`, `mention` and `reply`; all four by default. Comma separated |

`edit` replaces all properties of your message, so name every property you
keep.

`post-batch` posts the messages as one step: all of them or none. It
prints one `#SEQ posted` line per message, then the session as `post`
does. Use it to ask several questions at once; see "Asking several
questions" in the realtime guide.

`list` prints one row per channel with the columns `TYPE`, `NAME`, `STATE`,
`TITLE` and `LAST_SEQ`. When you have unread messages in a channel, the row
ends with their number after `LAST_SEQ`, such as `42 (2 unread)`, or
`(100+ unread)` at the cap. `-o json` prints `read` on each channel where
you have a read marker.

`mark-read` moves your read marker on a channel and prints the result:

```text
marked read up to 42 (0 unread)
```

The marker never moves back, so the printed number can be above `--seq`.
`-o json` prints `{"seq", "unread", "last_seq"}`. Reading a channel with
`read` or `watch` never moves the marker; a post of yours does. The realtime
guide describes read markers and which messages count as unread.

The table output prints each message as a header line, `#seq  time  user (tool)  type`,
followed by its properties. A list property prints one item per line, each line indented below
the property name. A message that carries an action shows `action <name>: <status>`, and
`may: ...` lists what you may do with it now: its actions and `edit`, `delete`, `remove` or
`release`. Every line of message content starts with two spaces and a `|`,
and control and bidi characters are replaced, so content cannot pass for
output of its own. A ref shows `ID "title"`, or `(restricted)` when you may
not read the entity. A removed message shows `[removed by author]` or
`[removed]`. `-o json` prints one JSON object whose first key, `notice`,
warns that the content was written by other people and agents. Control,
format and line separator characters in it are written as `\uXXXX` escapes,
so the output is safe to show in a terminal and decodes to the same text.

`watch` waits for new, edited or removed messages after `--after-rev`
(default: the channel's rev when the watch starts). It prints the change and
exits 0. Without a change it prints `no change` and exits 2 after
`--timeout` (at most 1 hour). With `--follow` it prints every change until you
interrupt it, and then exits 0. Interrupting a watch without `--follow` exits
130. Another process's change usually wakes the watch within half a second
(see "Changes from other processes" in the realtime guide); `--poll` (1 to 60
seconds) is how often it rechecks in case that notice is lost. With
`-o json` each change is one line of JSON (JSON Lines). An error exits 1 at
once.

`action` runs an action on message `SEQ`, such as a promote that turns
the message into an entity. `read` lists under each message, after `may:`,
the actions and operations you may use on it now. The same rules apply as in the web app: your role
must allow the action, a promote needs your create permission, and an
action runs once per message. It prints the result:

```text
#3 action accept: done -> ITEM-12
```

A promote whose write had soft validation findings prints one `warning:`
line per finding after it. `-o json` prints `{"notice", "message",
"warnings"}`. `--release` frees a message's action that is stuck pending
after a failed promote, so the action can run again. Check first whether
the failed promote made its entity.

`session` shows a channel's session: its state, who it waits for, and the
message types you may post to move it:

```text
ITEM-1 incident (open)
session: detected (Detected), generation 0, working
may post: contained
```

`-o json` prints the same object as the MCP tool `read_session`. On a
channel type without a session it fails with `no_session` and exits 1.

`inbox` lists the sessions that wait on you now, oldest wait first, one
line per entry:

```text
RISK-1 breach-response Contained, input_required since 2026-10-27T09:00:00Z, waiting for the incident lead (you)
```

The line names the entity, the channel type and name, the session state
and status, when the session entered its state, and the waiting roles you
hold. `--limit` is 1 to 200 (default 50). When more entries follow, the
last line gives the `--cursor` for the next page. `-o json` prints the
whole answer, as `list_inbox` does over MCP. The realtime guide describes
which identity holds a role; with `--run-as` it is the job identity.

After the sessions, `inbox` prints the channels with messages you have not
read:

```text
Unread channels:
RISK-2 breach-response/7m2c: 3 unread (read up to 11 of 14)
```

Each line names the entity, the channel type and name, the unread count,
your read marker and the channel's last sequence number. When more than 50
channels have unread messages, a last line says how many are shown. When
no channel has unread messages, the section is `No unread channels.` A
`--cursor` page has no unread section, because it does not compute it.

Then `inbox` prints the unread messages that mention you or reply to one
of yours, newest first:

```text
Mentions and replies:
ITEM-1 case #3: integration:triage-bot mentioned you (2026-10-27T09:00:00Z)
ITEM-1 case #2: integration:triage-bot replied to #1 (2026-10-27T08:55:00Z)
```

Each line names the entity, the channel type and name, the message's
sequence number, its author, and whether it mentions you or replies to
your message. A line carries no message text; read it with
`rela channel read`. When more than 50 messages address you, a last line
says how many are shown. When there are none, the section is
`No mentions or replies.` A `--cursor` page has no such section.
`rela channel mark-read` on the channel clears its entries. To mention
someone in `rela channel post`, put the name in a code span in a markdown
property; the realtime guide describes the forms. Over the CLI you are your
login, or the job identity with `--run-as`, so the section lists mentions
of that key only. With person mapping on, a login receives replies but no
mentions.

Without `waiting` in `--kinds` the sessions are left out and `--cursor` is
refused.

The CLI opens the project itself; it does not talk to a running
`rela-server`. Each call applies `acl.yaml` for the CLI's identity, as
`rela lease` does. A signal (a message type with `persist: ephemeral`) lives
only in the process that receives it, so the CLI cannot post one and answers
`signals_not_kept`.

Errors exit 1. A missing entity, and one you may not read, give the same
answer as `rela show`. A refusal names its type, such as
`channel_read_denied: ... (rule: ...)`, `invalid_message: ...` or
`rate_limited: ...; retry in 5s`. An unexpected error answers
`channel request failed`; the details are in the log.

---

### rela reconcile diff

Compare the entities and relations of this project with another rela. The
command uses `POST /api/v1/_reconcile` on the remote. It asks the remote for
fingerprints of ranges of addresses and lists only the ranges that differ, so
two projects that are almost the same cost a few requests.

```bash
rela reconcile diff --remote URL [--types T1,T2,...]
                    [--token-secret NAME | --token-file FILE | --token-env VAR]
                    [--auth-header NAME] [--exit-code] [--timeout 10m] [--max-round-trips N]
```

The command compares two views, not two stores. Each side shows only what its
reader may see. The local side reads as your rela identity. The remote side
reads as the identity the credential has there. When the two identities see
different rows or fields, those show up as differences. To compare full
stores, use identities that read everything on both sides.

| Option                  | Description                                                                                          |
| ----------------------- | ---------------------------------------------------------------------------------------------------- |
| `--remote`              | Base URL of the remote rela, such as `https://rela.example.com`. No user, query or fragment          |
| `--types`               | Entity and relation types to compare, comma separated. Default: every type in the local schema      |
| `--token-secret`        | Name of a global secret that holds the credential, from `.rela/secrets.yaml` or its systemd credential. The name starts with `remote_credential.` |
| `--token-file`          | File that holds the credential. A warning is logged when others can read it                          |
| `--token-env`           | Environment variable that holds the credential, such as `RELA_RECONCILE_TOKEN`                       |
| `--auth-header`         | Header that carries the credential. Default `Authorization`, which sends it as a bearer token       |
| `--allow-insecure-http` | Allow plain `http` to a host that is not loopback                                                    |
| `--exit-code`           | Exit 1 when the two sides differ and 2 on an error. Without it, differences exit 0                   |
| `--timeout`             | Time limit for the whole comparison. Default 10 minutes                                              |
| `--max-round-trips`     | Maximum number of requests to the remote, retries included. Default 1000                             |

There is no flag that takes the credential itself, so it does not show up in
the process list or your shell history. The command reads a credential only
from the secret, file or variable you name, never from a default, so a
mistyped `--remote` does not receive one. Name at most one of the three. A
named secret, file or variable that is empty or unset is an error. Without
any of these options the command sends no authentication header.

`--token-secret` reads only a name that starts with `remote_credential.`,
such as `remote_credential.upstream`, from the global section of the
secrets (`.rela/secrets.yaml`, or the project's systemd credential when it
has one). Per-script overrides are ignored. No Lua script can be granted
such a secret, so a script cannot send the credential elsewhere:

```yaml
# .rela/secrets.yaml (mode 0600)
remote_credential.upstream: <token>
```

rela issues no credentials of its own. The credential is
whatever the identity edge in front of the remote accepts, such as a
machine-client credential for an OIDC identity proxy, sent in the
header that proxy reads (`--auth-header`). The remote's `acl.yaml` decides
what that identity reads. See the server security guide, "Sync clients and other
machine clients".

The remote learns some of your local addresses. To split a range, the command
sends local addresses as range bounds. A range with at most 256 local
elements is listed instead of split. The counts the remote gives for the parts
of a split must add up to its count for the whole, or the command stops with
an error. Plain `http` to a host that is not loopback is refused, with or
without a credential, because the requests carry these addresses and the
answers could be changed on the way.

A relation type needs an entity type at each of its ends in `--types`. A
relation is compared only when both of its ends are rows of the listed entity
types that the reader may see. The types must exist in the schema on both
sides. When the remote does not know a type, it refuses the request; narrow
`--types` to the types both sides share.

The output has three lists: what is only here (`+`), what is only on the
remote (`-`), and what is on both sides with a different content hash (`~`).
An entity shows as `type/id`, or `type/id@face` for a face. A relation shows
as `from--type--to`. When a policy hides a meta key of a relation type, the
side with that policy cannot serve that type. The type is then listed under
`Not compared` with the side and the reason, and is not counted as a
difference. `-o json` prints one object with `remote`, `principal`, `same`,
`only_local`, `only_remote`, `differing`, `skipped` and `round_trips`. Each
entry of `skipped` has `refused_by`: `local` or `remote`.

When the remote answers 429 or 503, the command waits for the time it names
in `Retry-After`, at most one minute, and tries again. It does not follow
redirects. It stops with an error on an answer that breaks the protocol.

---

### rela remote

Sync with the remotes declared in `remotes.yaml`, and act on their conflict
lists. See [Syncing with a remote](remote-sync.md) and
[Two-way sync](remote-sync-two-way.md).

```bash
rela remote pull <name> [--dry-run] [--allow-gone N]
rela remote conflicts <name>
rela remote resolve <name> <local> [field] --take local|remote
rela remote resolve <name> <local> [field] --dismiss
rela remote link <name> <local> <address>
```

| Command | Description |
| --- | --- |
| `pull` | Sync a remote in remotes.yaml: pull the rows it maps, and push local changes when it has push. |
| `conflicts` | List the conflicts a remote holds for a person to resolve. |
| `resolve` | Resolve a held conflict to one side and sync, or dismiss what the latest rule left. |
| `link` | Link an uncertain create to the remote row it made. |

| Option | Description |
| --- | --- |
| `--dry-run` | `pull`: report what the pull would do, and write nothing. |
| `--allow-gone N` | `pull`: confirm that up to `N` detaches and deletes, in either direction, may apply in this run, above the remote's `max_gone`. |
| `--take local\|remote` | `resolve`: the side whose value wins. |
| `--dismiss` | `resolve`: remove the entries the `latest` rule left; changes no data. |

`<local>` is a local entity id, or for a relation the local relation key
that `rela remote conflicts` shows. Without `[field]`, `resolve` acts on
every entry of the row. `link` takes the remote row's address as
`type/id`, of the remote type the local type maps from. It writes neither
side; the next sync compares the two rows. Every command takes `-o json`.

---

### rela validate

Validate project configuration files.

```bash
rela validate
```

Checks `schema.yaml`, `app.yaml` and, when the project has one,
`flows.yaml` (its flows and its [triggers](flows.md#load-checks)) for:

- Unknown/misspelled keys
- Invalid cross-references (forms, lists, views)
- Invalid entity types, relations, and properties
- View traversal correctness
- Dashboard and command configuration

It also checks `connections.yaml` when the project has one. An invalid
`connections.yaml` stops every rela command and server from starting, so
`rela validate` reports it first.

It also resolves each transform's `sandbox.read` paths on disk, as an export
would before every run (see [transforms.md](transforms.md#reading-project-files)).

**Examples:**

```bash
rela validate
```

Pass `--check` to also validate the entity graph:

```bash
rela validate --check cardinality --check properties --check validations
```

**Exit codes:**

| Code | Meaning |
| ---- | ------- |
| `0`  | Every rule was evaluated over the whole project, and all passed. |
| `1`  | Every rule was evaluated, and at least one violation was found. |
| `2`  | Some input could not be read, so the run is **incomplete**. The offending files are named in the output. |

Exit `2` takes precedence over exit `1`. A run that could not read all of
its input cannot support a claim about the rules, including the claim that
the violations it reported are all of them. The usual cause is an entity
whose YAML frontmatter does not parse, most often an unquoted scalar
containing a colon followed by a space — quote it:

```yaml
title: "Something: with a colon"
```

Treat exit `2` as a failure in CI. "All validations passed." is printed only
when the run actually read everything.

Note that `--check cardinality` on its own only scans the entity types that
declare a cardinality bound, so it reports an unreadable file only for those
types. `--check properties` and `--check validations` scan all types.

`rela validate` also lints `classification.yaml` when the file exists. See
[Data Classification](classification.md).

It also checks `flows.yaml` when the file exists, as `rela flow validate`
does. See [Flows](flows.md).

---

### rela flow

Work with the flows in `flows.yaml`, or run a Lua flow script.

```bash
rela flow validate        # check flows.yaml and the schema transitions
rela flow show            # list the flows, also the headless ones
rela flow show onboarding # print one flow as a Mermaid state diagram
rela flow show schema.ticket-status # print a headless flow
rela flow start onboarding PER-12   # start a run by hand
rela flow runs [--flow onboarding]  # list the runs you can read
rela flow cancel RUN-4OSX           # cancel an unfinished run
rela flow scripts/create-ticket.lua   # run a Lua flow script
```

`rela flow validate` exits `1` and prints one line per problem, each with
the key it is about, when `flows.yaml` does not load. `rela flow show`
accepts `-o json`. It also lists the headless flows: the state machines
that `transitions:` declares on an enum type in `schema.yaml`, named
`schema.<type>`; see [Flows](flows.md#checking-the-file). A bare `rela flow <script.lua>` runs the script, as
before. A script file named after a subcommand (`validate`, `show`,
`start`, `runs` or `cancel`) needs a path, such as `rela flow ./show`.
`rela flow start`, `runs` and `cancel` work on runs; see
[Running flows](flows.md#running-flows).

---

### rela classification

Maintain `classification.yaml`, which records what kind of data each field
holds. See [Data Classification](classification.md).

```bash
rela classification sync [--dry-run]
rela classification lint
rela classification report
```

`sync` creates the file or adds new fields as `needs-review`, follows
renames recorded in `migrations/`, and reports stale entries without
deleting them. `lint` exits 1 when a field has no entry, is still
`needs-review`, or no longer exists in the schema. `report` shows inferred
subjects, the types each subject reaches, and derived labels with the
fields behind them. None of the commands opens the store.

`rela acl audit` also lists what each role can read of the labeled data
(`C*` rules, low severity). These findings never change its exit code;
`--no-classification` leaves them out.

---

### rela version

Print version information.

```bash
rela version
```

## rela-server

`rela-server` is a separate binary. It serves the REST API, live events and
remote MCP. `rela-deck`, from the
[rela-deck](https://github.com/sourcehaven-bv/rela-deck) repository, takes the
same flags and adds the [data-entry web app](data-entry.md). Run `rela-server -h` for every flag; this
section covers the flags documented in this reference.

| Flag | Description |
| ---- | ----------- |
| `--config-editing` | Turn on the in-app [Configure space](data-entry.md#configure-space). Principals holding `config:edit` can then change `schema.yaml`, `app.yaml` and the `flows.yaml` triggers from the browser. Off by default. Env: `RELA_CONFIG_EDITING=1`. |

The server refuses to start with `--config-editing` when any of these is true:

- it also runs with `--read-only`;
- the project has no `acl.yaml`;
- it has no identity source (`-jwt-*` flags, `--principal-header`, or
  `$RELA_DEV_USER`);
- it is the PostgreSQL build;
- the schema file is the legacy `metamodel.yaml`.

```bash
rela-deck -project /path/to/project --config-editing
```
