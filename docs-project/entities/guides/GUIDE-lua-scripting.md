---
audience: advanced
id: GUIDE-lua-scripting
order: 10
status: published
summary: Programmable automation with embedded Lua
title: Lua Scripting
type: guide
---

Rela includes an embedded Lua scripting runtime for programmable access to the entity graph.
Scripts can query, mutate, analyze, and export data—enabling automation beyond what's possible
with the CLI or MCP tools alone.

## Quick Start

### Via MCP (AI Assistants)

```lua
-- lua_eval: Execute inline Lua code
local tickets = rela.list_entities("ticket", "status=open")
rela.output({count = #tickets})
```

### Via CLI

```bash
# Run a script file
rela lua scripts/report.lua

# Pass arguments
rela lua scripts/migrate.lua --from=v1 --to=v2

# Run an interactive flow (with user prompts)
rela flow scripts/create-ticket.lua
```

### Shebang Support

Scripts can include a shebang line for direct execution from the command line:

```lua
#!/usr/bin/env -S rela script
local entities = rela.list_entities("ticket", "status=open")
rela.output({count = #entities})
```

```bash
chmod +x scripts/report.lua
./scripts/report.lua
```

The shebang line is automatically stripped before execution. Line numbers in error
messages remain accurate.

### Script Location

Scripts executed via `lua_run` must be in the `scripts/` directory. Code that
several scripts share goes in `lib/`, as modules (see
[Sharing code between scripts](#sharing-code-between-scripts)):

```text
project/
├── scripts/
│   └── report.lua
├── lib/
│   └── fmt/
│       └── date.lua      -- require("fmt.date")
├── entities/
└── schema.yaml
```

## Sharing code between scripts

Put shared code in a module under the project's `lib/` directory, and load it
with `require`. Any script can use it: actions, documents and export
renders, trigger scripts in `flows.yaml` (`script:` with `lua:` or `file:`), scheduled tasks, validation
rules, flows, `rela script` and the MCP `lua_run`/`lua_eval` tools.

A module is a Lua file that returns a value, usually a table of functions:

```lua
-- lib/fmt/date.lua
local M = {}

function M.iso(y, m, d)
  return string.format("%04d-%02d-%02d", y, m, d)
end

return M
```

```lua
-- actions/stamp.lua
local date = require("fmt.date")
return { message = "Stamped " .. date.iso(2026, 10, 14) }
```

**Names.** A module name is one or more dot-separated segments of lower-case
letters, digits and underscores. Each dot is a directory:
`require("fmt.date")` loads `lib/fmt/date.lua`. Any other name raises an
error. The first segment may not be a built-in name (`rela`, `http`, `ai`,
`crypto`, `mail`, `string`, `table`, `math`, `coroutine`, `os`, `io`,
`debug`, `package`, `channel`, `utf8`, `bit32`). `require("string")`,
`require("table")`, `require("math")` and `require("coroutine")` return the
standard library.

**Loading.** A module runs the first time a script requires it. Later calls
in the same run return the same value without running it again. If the
module returns nothing, `require` returns `true`. Every run starts fresh, so
an edited module takes effect on the next run, as an edited script does. A
module whose loading fails is not cached; requiring it again tries again. A
module that requires itself, directly or through other modules, raises
`require cycle: a -> b -> a`.

**What a module can do.** A module runs with the permissions of the script
that required it. In a validation rule, which cannot write, a module cannot
write either. `http` and `ai` exist in a module only when the calling script
was granted them. A module shares the script's global variables, so declare
your variables `local` and return what callers need. In a script with
`allow_acl_bypass:`, a module can also call `rela.bypass_acl`, so review the
modules such a script requires as part of the script.

**Rules for module code:**

- Do not read per-call globals such as `entity` at the top level of a module.
  A validation rule loads a module once and then runs it for every entity, so
  the top level would only ever see the first entity. Pass the entity to a
  function instead: `require("rules.status").draft(entity)`.
- Do not yield (`coroutine.yield`, `rela.flow.emit`) at the top level of a
  module. Doing so raises an error. Yield from a function the module returns.
- `rela.cache` inside a module uses the cache of the script that required it.
  In inline code, which has no cache, `rela.cache` raises an error as it
  would in the inline code itself.

**Errors.** An error inside a module names the module file and line, for
example `lib/fmt/date.lua:3: bad argument`. The error panel in the data-entry
app shows that line of the module.

**Where modules are not available.** Data migration steps cannot use
`require`: re-running a migration must give the same result as the first
run, and a module may have changed since. Mail transport scripts
(`.rela/mail.yaml`) and the docs build run without project files, so
`require` of a module raises an error there.

On the SQLite build, `rela db load` stores the `.lua` files under `lib/` in
`rela.db` with the other scripts. Other files in `lib/` are not stored.

## Interactive Flows

Interactive flows allow Lua scripts to present forms to users and receive input. The script
suspends at each form, waits for user input, then continues execution. This enables multi-step
wizards, guided entity creation, and interactive data collection.

### Running a Flow

```bash
rela flow scripts/create-ticket.lua
```

### Executable Scripts

Flow scripts can be made directly executable with a shebang:

```lua
#!/usr/bin/env -S rela flow
-- Your flow script here

local event = rela.flow.emit({
    type = "form",
    -- ...
})
```

Then run directly:

```bash
chmod +x scripts/create-ticket.lua
./scripts/create-ticket.lua
```

### The emit() Function

Use `rela.flow.emit()` to present a form and wait for user response:

```lua
local event = rela.flow.emit({
    type = "form",
    title = "Create Ticket",
    fields = {
        {name = "title", type = "text", required = true},
        {name = "priority", type = "select",
         options = {{"high", "High"}, {"medium", "Medium"}, {"low", "Low"}}},
    },
    actions = {
        {"submit", "Create"},
        {"cancel", "Cancel"},
    },
})

if event.action == "cancel" then
    return
end

rela.create_entity("ticket", {
    title = event.data.title,
    priority = event.data.priority,
})
```

### Form Specification

| Property | Type | Required | Description |
|----------|------|----------|-------------|
| `type` | string | yes | Must be `"form"` |
| `title` | string | no | Form title |
| `description` | string | no | Help text shown below title |
| `fields` | array | yes | Field definitions (see below) |
| `actions` | array | yes | Action buttons (see below) |

### Field Types

| Type | Options | Returns |
|------|---------|---------|
| `text` | `required`, `default`, `placeholder`, `lines` | string |
| `select` | `options`, `required`, `default` | selected value |
| `multi-select` | `options`, `required`, `default` | array of values |
| `boolean` | `default` | true/false |
| `number` | `required`, `default`, `min`, `max`, `step` | number |
| `date` | `required`, `default`, `min`, `max` | "YYYY-MM-DD" |
| `markdown` | `content`, `label` | (display only, no data) |

### Field Properties

| Property | Type | Description |
|----------|------|-------------|
| `name` | string | Field identifier (required, except for markdown) |
| `type` | string | Field type (required) |
| `label` | string | Display label (defaults to the raw field name) |
| `content` | string | Markdown content (required for markdown fields) |
| `required` | boolean | Whether field is required |
| `default` | varies | Default value |
| `placeholder` | string | Placeholder text (text fields only) |
| `lines` | number | Number of lines for textarea (text fields only) |
| `options` | array | Options for select/multi-select: `{{"value", "Label"}, ...}` |
| `min`, `max` | number/string | Bounds for number or date fields |
| `step` | number | Step increment for number fields |

### Markdown Fields

Markdown fields display formatted text within a form. They don't collect user input—use them to
provide instructions, context, or visual separators between input fields:

```lua
fields = {
    {type = "markdown", content = "## Instructions\nPlease fill out the form below."},
    {name = "title", type = "text", required = true},
    {type = "markdown", content = "---\n*Additional options:*"},
    {name = "priority", type = "select", options = {{"high", "High"}, {"low", "Low"}}},
    {type = "markdown", label = "Note", content = "Fields marked with * are required."},
}
```

Markdown fields support:

- `content` (required): The markdown text to display
- `label` (optional): A title shown above the content

### Actions

Actions are defined as tuples: `{id, label}` or `{id, label, style}`:

```lua
actions = {
    {"submit", "Create"},           -- Default style
    {"cancel", "Cancel", "warning"}, -- Warning style
}
```

Styles: `primary`, `warning`, `danger`

### Event Response

When a form is submitted, `emit()` returns an event table:

```lua
{
    action = "submit",  -- The action ID the user chose
    data = {            -- Field values (for submit-like actions)
        title = "My Ticket",
        priority = "high",
    },
}
```

### Multi-Step Flows

Scripts can present multiple forms in sequence:

```lua
local data = {}

-- Step 1: Basic info
local e1 = rela.flow.emit({
    type = "form",
    title = "Step 1: Basic Info",
    fields = {
        {name = "title", type = "text", required = true},
        {name = "kind", type = "select",
         options = {{"bug", "Bug"}, {"feature", "Feature"}}},
    },
    actions = {{"next", "Next"}, {"cancel", "Cancel"}},
})
if e1.action == "cancel" then return end
data.title = e1.data.title
data.kind = e1.data.kind

-- Step 2: Details
local e2 = rela.flow.emit({
    type = "form",
    title = "Step 2: Details",
    fields = {
        {name = "description", type = "text", lines = 5},
        {name = "priority", type = "select",
         options = {{"high", "High"}, {"medium", "Medium"}, {"low", "Low"}}},
    },
    actions = {{"back", "Back"}, {"submit", "Create"}, {"cancel", "Cancel"}},
})
if e2.action == "cancel" then return end
if e2.action == "back" then
    -- Handle back navigation (use goto or restructure as loop)
end
data.description = e2.data.description
data.priority = e2.data.priority

rela.create_entity("ticket", data)
```

### Error Handling

Validation errors (invalid form spec) raise Lua errors. User cancellation is handled via
actions, not errors:

```lua
-- Handle cancel action explicitly
if event.action == "cancel" then
    print("User cancelled")
    return
end
```

Transport errors (e.g., terminal not interactive) also raise Lua errors.

## Before-save hook mode

A [before-save hook](flows.md#before-save-hooks) runs in a reduced mode of
Lua. It is a pure function from the proposed values to new values, so it can
run on every save without slowing rela down or reaching anything it should
not.

What a hook has:

- the `string`, `table`, `math` and `coroutine` libraries, and the base
  functions such as `tostring`, `tonumber`, `pairs` and `ipairs`;
- `entity`, the proposed values, and `old_entity`, the stored values or
  `nil` on a create;
- `error(message)`, which refuses the save with that message;
- the RE2 helpers `re.find` and `re.replace`.

What a hook does not have:

- the `rela` table, `http`, `mail`, `ai`, `crypto` and every other module;
- `require`, `load`, `loadstring`, `dofile`, `loadfile`, `getfenv`,
  `setfenv` and `collectgarbage`;
- `io`, `os` and `debug`;
- `string.find`, `string.match`, `string.gmatch`, `string.gfind` and
  `string.gsub`. Lua patterns can take a very long time on some inputs; the RE2 helpers run in
  linear time.

### RE2 helpers

- `re.find(s, pattern)` returns the whole match and then each capture group,
  or `nil` when `pattern` does not match.
- `re.replace(s, pattern, replacement)` replaces every match. `$1` in
  `replacement` is the first capture group.

`pattern` must be a string literal in the hook file, so rela compiles it
once when it loads the hook. A pattern that is a variable or is built with
`..` is refused at load time. Patterns use
[RE2 syntax](https://github.com/google/re2/wiki/Syntax), not Lua patterns:
write `\\.` in a Lua string for a literal dot.

```lua
local _, user, domain = re.find(entity.email, "^([^@]+)@(.+)$")
entity.slug = re.replace(string.lower(entity.title), "[^a-z0-9]+", "-")
```

### Inputs, outputs and limits

- Each value is a string, and a list is a table of strings. A boolean is
  `"true"` or `"false"`, a date is in ISO form. File, external ref and rows
  properties are not passed in, and a hook may not set them.
- Assign `nil` to remove a value. A value you do not touch stays as it is.
- Each call gets a fresh Lua state, so nothing a hook stores survives to the
  next save.
- A hook must finish within 20 ms. A value over 64 KiB is refused before the
  hook runs, and so is a value the hook returns over 64 KiB. Memory a hook
  uses while it runs is bounded only by the deadline.
- A refusal message is cut to 500 characters, and line breaks are removed.

## API Reference

### Query Functions

| Function | Description | Returns |
|----------|-------------|---------|
| `rela.get_entity(id)` | Get entity by ID | table or nil |
| `rela.list_entities(type, opts?)` | List entities of a type (bounded) | table (array) |
| `rela.search(query, limit?)` | Full-text search | table (array) |
| `rela.get_relations(opts?)` | Get relations with filters | table (array) |
| `rela.trace_from(id, depth?)` | Trace outgoing dependencies | table (tree) |
| `rela.trace_to(id, depth?)` | Trace incoming dependencies | table (tree) |
| `rela.find_path(from, to)` | Find shortest path | table (array) or nil |
| `rela.principals_with_role(role)` | User entities holding `role` through IdP roles stored by the webhook | table (array of ids) |

`rela.principals_with_role(role)` answers from the roles the IdP webhook
stored (see "Stored asserted roles" in GUIDE-acl-security). It returns the
ids of the user entities whose stored IdP roles map to `role` through
`asserted_role_assignments`, sorted. Roles granted by `assignments:`, groups
or role relations are not included. Only ids the script can read are
returned. A role that `acl.yaml` does not declare raises an error, and so
does a runtime without the role store, such as a validation rule.

#### Reads are bounded

**`rela.list_entities` never returns more than 2000 rows.** There is no
spelling for "give me everything" — an unbounded read of a large type is the
failure this bound exists to prevent, and leaving it as the default would make
the dangerous path the shortest one.

```lua
local tickets = rela.list_entities("ticket")                      -- up to 2000
local recent  = rela.list_entities("ticket", { limit = 50 })      -- up to 50
local open    = rela.list_entities("ticket", "status=open")       -- filter shorthand
local both    = rela.list_entities("ticket",
                  { filter = "status=open", limit = 50 })
```

`limit` may lower the bound but never raise it: asking for more than 2000
clamps rather than erroring, so a script can say "as much as possible" without
hard-coding the number. `limit = 0` is **an error, not "unbounded"** — it means
unbounded on `store.ListEntitiesPage`, and silently inheriting the opposite
meaning here would be the worst kind of near-miss.

The bound stops the read at the source. Rows past the limit are never loaded,
gated, or converted — this is a real saving, not a slice after the fact.

**Iterating past the bound is not yet possible.** Cursor paging is planned;
until it lands, `{cursor = ...}` is *rejected* rather than accepted-and-ignored,
so a script written against the future API fails loudly here instead of
silently re-reading the first page forever. The same applies to any unknown
option: a typo'd key raises rather than being skipped.

One caveat worth knowing: with a `filter`, the bound applies to rows
**examined**, so a `limit` of 50 can return fewer than 50 matches. Without a
filter it is exact.

#### Listing one face

For a type with `faces:`, `list_entities` returns each entity at the face the
project's default world serves. To list the rows of one face instead, name it:

```lua
local concepts = rela.list_entities("document", { face = "concept" })
for _, d in ipairs(concepts) do
  print(d.id .. "@" .. d.face)   -- every row has face "concept"
end
```

An entity without a row at that face is left out. A face the type does not
declare raises an error, so a typo cannot pass as an empty result.
`admin.list_entities` takes the same option and checks it the same way.
`face` combines with `filter` and `limit`.

#### Relation filters

`rela.get_relations` takes an **options table** — `{from = ..., type = ...,
to = ...}` — where each key is optional and must be a **string**. Omitting a
key means "no constraint on that field"; omitting the table entirely returns
every relation.

```lua
local rels = rela.get_relations({ from = e.id, type = "implements" })
```

A non-string option raises rather than being ignored, because silently
dropping it would widen the query to the whole graph while the script reads
the answer as filtered:

```lua
rela.get_relations({ from = 12345 })   -- error: option "from" must be a string
rela.get_relations(e.id)               -- NOT a filter: a bare id is not a
                                       -- table, so this returns EVERY relation
```

`get_relations` is bounded like `list_entities`. It returns at most 2000
relations, and a `limit` option lowers that bound by the same rules
(`limit = 0` is an error, a larger value clamps). Hidden edges do not count
toward the limit. Unknown option keys are still ignored here, for older
scripts. A store failure raises an error instead of returning a short list.

```lua
local first = rela.get_relations({ type = "implements", limit = 100 })
```

### History Functions

| Function | Description | Returns |
|----------|-------------|---------|
| `rela.history(addr)` | The entity's versions, oldest first | table (array) or nil |
| `rela.get_version(addr, n)` | The entity as it was at version `n` | table or nil |
| `rela.version_by_tag(addr, name)` | The entity as it was at the tagged version | table or nil |
| `rela.version_token(addr)` | A token for the entity's current state | string or nil |
| `rela.tag_version(addr, name, opts?)` | Tag a version | number, or nil and `"conflict"` |
| `rela.untag_version(addr, name)` | Delete a tag | boolean |
| `rela.tagged_entities(name, opts?)` | The entities with a version tagged `name`, deleted ones included | table (array) |

Version history exists on the SQLite and PostgreSQL backends. On any other
backend both functions raise `version history is not supported on this storage
backend`, for a missing entity too. They never return an empty history there,
because a script comparing against an old version would read "no history" as
"never changed".

Each row of `rela.history` has `version`, `op` (`create`, `update`, `rename`,
`delete`, or `purge` for a row whose content an operator purged), `type`, `face`, `created_at` (RFC 3339), `user`, `tool`,
`triggered_by`, `prev_id` (set by a rename) and `tags` (the names of the
version tags that point at it). A version that comes from an accepted proposal
also has `proposed_by`, a table with `changeset`, `user` and `tool`. There is no content hash: the
stored one covers fields the script may not see.
`rela.get_version` returns the same table as `rela.get_entity`, plus `version`;
its `mod_time` is when that version was captured. The table is the version as
it was written: `type` and the properties are the ones it had then. It also has
`schema`, the hash of the schema the version was written under, and
`current_schema`, true when that is the schema in force now. A script that
compares an old version with current type or property names can check
`current_schema` first.

```lua
local h = rela.history("TKT-1")
local base = rela.get_version("TKT-1", h[#h].version)
```

Both read the face `addr` names, or the face a bare id resolves to, the same way
`rela.get_entity` does. In a world that falls back to another face, a bare id can
resolve to that stand-in face, so check each row's `face` or name the face in
`addr`. An entity the script may not read answers nil, as does
a deleted one, and so does a version number the history does not have.

A version that exists but cannot be served raises an error that starts with
`rela.get_version: version_unreadable:` (or `rela.version_by_tag:` for a
tag). That happens for a purge row, which keeps no content, and for a version
the read permission on the current entity does not cover: one of another face,
one of another type that the schema still declares or that a conversion
changed, or one from an earlier lifecycle of the id (before a delete, create
or purge). Use `pcall` to handle it. A
version written under a type that a data migration renamed or removed is
served: the schema no longer declares that type, so the permissions of the
current type apply. A property the current type does not declare is left out
and listed as redacted, so `e:is_redacted(name)` tells it apart from an empty
value.
A snapshot is redacted for the script's principal. A field whose
`visible:` grant depends on relations stays hidden, because the current graph
cannot show what the relations were at that version.

Versions are captured by a background sweep. The newest version can lag the
live entity by one sweep interval, and a new entity can have no version yet,
which gives an empty history. A script that needs the version it saw before
should store its `version` number and read it back with `rela.get_version`.

#### Version tags

A version tag names one version of an entity, so a script can find it again
without storing the number. A sync script tags the version it pushed and diffs
against it on the next run:

```lua
local base = rela.version_by_tag("TKT-1", "sync/jira")    -- nil on the first run
local tok = rela.version_token("TKT-1")
-- ... push the entity, comparing against base ...
local v, why = rela.tag_version("TKT-1", "sync/jira", { expect = tok })
if not v then rela.output("TKT-1 changed during the push: " .. why) end
```

- `rela.version_by_tag(addr, name)` returns the same table as
  `rela.get_version`, or nil when the tag, the entity or the version is absent.
  It raises `version_unreadable` like `rela.get_version`.
- `rela.version_token(addr)` returns a token for the current state the script
  can read, or nil. The token covers what the script can see: a script whose
  read is redacted gets a token over its redacted read, and a tag with
  `expect` compares it against the same read. Such a tag ignores changes to
  fields the script cannot see.
- `rela.tag_version(addr, name, opts)` tags the current state and returns its
  version number. `opts.expect = token` tags it only while it still matches the
  token, and returns nil and `"conflict"` otherwise. `opts.version = n` tags
  version `n` instead. Tagging an existing name moves it.
- `rela.untag_version(addr, name)` returns true, or false when there was no
  such tag.

Names are lowercase with at most one namespace segment (`reviewed`,
`sync/jira`). A tag needs `update` on the entity, and a name `ns/...` also
needs the permission `tag:ns`. An entity the script may not read fails like a
missing one: `entity not found`. `allow_acl_bypass` does not cover tags:
`admin` has no tag functions, and a tag inside `rela.bypass_acl` is still
checked against the script's principal.

`rela.tag_version` and `rela.untag_version` exist in action scripts,
scheduled scripts, background trigger scripts and MCP scripts. They are
absent in an inline trigger script, and a tag write inside a store
transaction is refused (`ErrTagInTx`). Tag from a background script or a
scheduled script.

#### Baseline and compare

`rela.tagged_entities(name, opts)` lists every entity with a version tagged
`name`. Use it to freeze a set of entities under one tag, such as a baseline
for an audit, and later compare the set with the current state.
`opts.type = "<type>"` keeps one entity type. Each row has:

- `id`, `face` and `addr` (`ID` or `ID@face`): where the entity lives now. A
  renamed entity is listed under its new id.
- `type`: the type now, or the type of the tagged version for a deleted entity.
- `version`: the number of the tagged version, as `rela.version_by_tag` and
  `rela.history` number it. It is `0` in one rare case: the entity was deleted
  and a later entity took its id and was renamed away, so the tagged version
  is no longer in the history listed under that id.
- `deleted`: true when the entity was deleted after it was tagged.

```lua
-- Freeze: tag the current state of every maatregel.
for _, m in ipairs(rela.list_entities("maatregel")) do
  rela.tag_version(m.id, "baseline/audit-2026")
end

-- Compare: what changed since the baseline?
for _, r in ipairs(rela.tagged_entities("baseline/audit-2026", {type = "maatregel"})) do
  if r.deleted then
    rela.output(r.id .. ": deleted")
  else
    local base = rela.version_by_tag(r.addr, "baseline/audit-2026")
    local now = rela.get_entity(r.addr)
    if base and base.properties.status ~= now.properties.status then
      rela.output(r.id .. ": " .. tostring(base.properties.status) .. " -> " .. tostring(now.properties.status))
    end
  end
end
```

An entity created after the baseline has no tag, so compare the tagged list
with `rela.list_entities` to find new entities.

The list follows the history read rules. A live entity is listed when the
script may read it now. A deleted entity is listed only when the principal
holds the `history:read` permission and no face restriction in the
principal's grants for that type hides the face of the row. A deleted entity
has no current properties, so the conditions of a read grant cannot be checked
against it; the permission stands in for them. This is the rule the history
endpoint of the data-entry API applies. When other faces of the id are
still live, they must be of the same type and the principal must be able to
read one of them. Every other row is left out, so a hidden entity looks like one
that was never tagged. `rela.version_by_tag` reads live entities only, so a
deleted row gives the id and type but not the content.

The list costs one store query for the tags and one read check per entity
type, whatever the number of rows. The list is not paged: it holds one row
per tagged entity face, so keep tag names specific to one baseline. On a backend without version history it
raises `version history is not supported on this storage backend`.

### Mutation Functions

| Function | Description | Returns |
|----------|-------------|---------|
| `rela.create_entity(type, props, content?, id?, opts?)` | Create entity; `opts.token = true` returns a write token | table, warnings?, token? |
| `rela.update_entity(id, props, content?, opts?)` | Update entity; `opts.expect` makes it conditional, and it or `opts.token = true` returns a write token; `opts.rows` changes single rows of rows properties | table, warnings?, token?; or nil and `"conflict"` |
| `rela.delete_entity(id, cascade?)` | Delete entity; `ID@face` deletes one face and its edges | boolean |
| `rela.create_relation(from, type, to, opts?)` | Create relation | table |
| `rela.delete_relation(from, type, to, opts?)` | Delete relation; `opts.face` names a content edge's tail | boolean |
| `rela.refresh()` | Reload graph from disk | boolean |

#### Writing to a content state (face)

When an entity type declares [content states](content-states.md), a create
must name the one it writes. Such a type stores no row at a default
coordinate, so there is nothing to fall back to. Pass the face in the
trailing options table:

```lua
-- An entity type declaring `faces: {draft, published}`
local policy = rela.create_entity("policy", {title = "Access control"},
                                  "body", nil, { face = "draft" })
policy.face  --> "draft"

-- A `scope: content` relation belongs to one face of its SOURCE
rela.create_relation(policy.id, "cites", "SRC-1", { face = "draft" })
```

Options accepted:

| Binding | Keys |
|---------|------|
| `rela.create_entity` | `face` |
| `rela.create_relation` | `face`, `content` |

The name must be one the type declares. A face on a type that declares none
is refused, as is a `scope: identity` relation given a face — such an edge
attaches to the entity rather than to one of its states.

Both creates **require** a face where the row or edge belongs to one. An
entity create on a faced type must name one: the type stores no row at a
default coordinate, so there is nothing to fall back to. A `scope: content`
relation from a faced entity must name one too: the edge belongs to one face,
and without one it would belong to none. A `scope: identity` relation takes no
face. Unknown keys and non-string values raise rather than being ignored, so a
typo cannot quietly become "no face". A script names a face **directly**; it is never derived
from a world, because a world resolves through a chain that can answer with
a fallback and a write must name the row it changes.

Both read-side tables carry the state they were read at — `entity.face` and
`relation.from_face`, empty on the default face — so a script can create a
sibling on the same face as something it just read. Relations have no
`to_face`: targets are faceless by construction.

#### Addressing a face on the other write bindings

| Binding | Addressing a face |
|---------|-------------------|
| `rela.update_entity` | `ID@face` selects that face |
| `rela.delete_entity` | `ID@face` deletes that face and the edges tailed at it, and the last face deletes the entity; a bare id of a faced entity raises, naming its faces |
| `rela.create_relation`, `rela.delete_relation` | `opts.face` names the edge's tail; `from` and `to` must be bare ids |

A face delete always removes the edges tailed at that face, whatever
`cascade` says: they are that face's content, as its properties are.
`cascade` guards the family delete only.

#### Validation warnings (multi-return)

`rela.create_entity` and `rela.update_entity` return TWO values: the
entity table (always present on success) and an optional warnings
table (`nil` when there are no warnings).

The contract follows **`string.gsub`** semantics — both returns can
be non-nil simultaneously, and the second is *additional success
information*, NOT an error indicator. This is the opposite of
`io.open`'s `(file, err)` shape, where the two are mutually
exclusive.

```lua
-- Existing scripts (single return) keep working:
local e = rela.update_entity("TKT-001", {title = "x"})
print(e.id)

-- Read warnings when you care:
local e, warnings = rela.update_entity("TKT-001", {title = ""})
-- e.id is set; the entity was persisted with title cleared.
-- warnings is a table when validation surfaced soft conditions:
for _, w in ipairs(warnings or {}) do
    print(w.code, w.path, w.detail)
    -- e.g. required_property_unset  /properties/title  This field is required
end
```

Each warning is `{code = string, path = string, detail = string}`.
Warning codes match those in
[`docs/data-entry/api-reference.md`](data-entry/api-reference.md).

**Hard errors still raise**. An entity with an unknown type or a
malformed ID prefix raises a Lua error — `pcall` catches it. Soft
validation conditions (missing required field, invalid enum value,
bad date) no longer raise; they show up in the warnings return so
the script can decide what to do.

```lua
-- Hard errors raise:
local ok, err = pcall(rela.update_entity, "BAD-PREFIX", {})
-- ok=false, err="entity not found: BAD-PREFIX"

-- Soft conditions don't raise:
local ok, e, warnings = pcall(rela.update_entity, "TKT-001", {title = ""})
-- ok=true, e is the entity, warnings is the validation findings.
```

`opts.rows` changes single rows of a rows property by row key, with the
operations described in [row keys and row operations](schema.md):

```lua
rela.update_entity("ORD-7", nil, nil, {rows = {lines = {
  {op = "update", key = "a1", values = {qty = 3, note = rela.sync.EMPTY}},
  {op = "remove", key = "b2"},
}}})
```

`rela.sync.EMPTY` in `values` clears that cell. An operation that cannot
apply raises, and nothing is written.

### Attach a rendered document: `rela.attach_render`

`rela.attach_render` renders a document or a list, converts it with a
[transform](export.md), and stores the result on a `file` property. Use it
to keep a dated PDF of a report on the entity it is about, such as an audit:

```lua
local att, err = rela.attach_render{
  entity   = entity.id,       -- the entity that gets the file
  property = "report",        -- a `file` property of that entity
  document = "audit_report",  -- a configured document, or
  -- list  = "open_findings", -- a configured list (give exactly one)
  entry    = entity.id,       -- the entry of an entity-anchored document
  format   = "pdf",           -- a registered transform, or "md"
  filename = "audit-report",  -- the extension is added when missing
}
if not att then
  return { message = "Report not attached: " .. err, message_type = "error" }
end
return { message = "Attached " .. att.name .. " (sha256 " .. att.sha256 .. ")" }
```

On success it returns a table `{name, size, sha256, mime}`. `sha256` is the
SHA-256 hash of the stored bytes, the same value the attachment listing
shows. On a refusal or a failure it returns `nil` and a message. A wrong
argument, such as an unknown option, a missing `filename`, or both
`document` and `list`, raises an error.

The options:

- `document` names a document from `data-entry.yaml`. An entity-anchored
  document needs `entry`; a standalone document must not have one. Only
  `script:` documents render. A `command:` document and an elevated document
  (`allow_acl_bypass`) are refused.
- `list` names a list from `data-entry.yaml`. It renders the table the list
  export renders: the list's columns, filters, `condition:`, sort and query
  scope.
- `format` names a transform from `transforms:` in `schema.yaml`, or `md`
  for the markdown itself. The conversion runs in the same confined runner
  as an export.
- `filename` gets the format's extension when it has none. An extension
  that does not fit the format is refused, so `report.txt` with `format =
  "pdf"` fails. A suffix that names no known type, as in `audit-v1.2`,
  counts as part of the name. A format whose type has no known extension
  gets `.bin`. Which extensions are known comes from the server's MIME
  table, which can differ between hosts.

The call acts as the script's principal and has no elevated mode:

- The render reads what the principal can read. Rows the principal cannot
  see are not in the file, exactly as in an export.
- A document with `permission:` needs that permission.
- The attachment is written like an upload of the same bytes. The principal
  needs `update` on the entity and may change the property. The property's
  `accept:`, `max:` and the attachment scanner apply. On a property with
  `max: 1` the new file replaces the old one.
- The audit log gets one `attach-render` record with the file name, size,
  hash and the document or list it came from, next to the record of the
  write itself.
- `rela.bypass_acl` does not widen it.

Which principal that is depends on where the script runs. In an action it
is the user who ran the action. In a background trigger script it is the
script's `run_as` identity, and in a schedule the task's identity. The
user whose save fired the trigger is not the principal. The audit
record names that user in `triggered_by`, as
`automation-job:<name>;by=<user>`.

The file can be downloaded by everyone who can read the target entity.
That audience may be wider than the principal that rendered it. A broad
`run_as` identity therefore renders rows the triggering user may not see
and stores them where that user can read them. Give a trigger script that
calls `rela.attach_render` a `run_as` whose reads match the entity's
readers.

The render and conversion run inside the script and count against the
script's timeout. A render that is still running at the timeout is
cancelled, and nothing is stored. Conversions share one bounded pool with
exports, so a busy server can make the call wait.

`rela.attach_render` exists in action scripts. In `rela-server` and the
desktop app it also exists in scheduled scripts and background trigger
scripts. In other runtimes, such as `rela scheduler`, `rela script` or MCP over stdio, it
returns `nil` and `"attach_render is not available in this runtime"`. It
is absent in an inline trigger script, in a document render and in a
validation rule.

A trigger that attaches on update fires again for its own write,
because attaching a file updates the entity. Guard it with a `where:` or
`when:` condition that the write does not keep true, such as a status change, or run it from an
action or a schedule instead.

### Attach bytes the script holds: `rela.attach_file`

`rela.attach_file` stores bytes the script already holds as a file on a
`file` property. Use it to keep a file you fetched with `http.request`, such
as an invoice PDF from an accounting system, on the entity it belongs to.
Readers then download it from rela under the ACL, instead of through a
public link:

```lua
local resp = http.request({ method = "GET", url = pdf_url })
local att, err = rela.attach_file{
  entity   = invoice.id,         -- the entity that gets the file
  property = "pdf",              -- a `file` property of that entity
  content  = resp.body,          -- the bytes, as a Lua string
  filename = "F001",             -- with `mime`, the extension is added when missing
  mime     = "application/pdf",  -- optional: the type the bytes must be
}
if not att then
  error("invoice PDF not stored: " .. err)
end
```

On success it returns a table `{name, size, sha256, mime}`, as
`rela.attach_render` does. `mime` there is the type a download of the file
serves. On a refusal or a failure it returns `nil` and a message. A wrong
argument, such as an unknown option, a missing `content` or a `content` that
is not a string, raises an error.

Lua strings hold bytes, so `content` can be binary. The bytes are stored
unchanged, unless the property's attachment processing rewrites them, as it
would for an upload.

`mime` is optional:

- Without it, the file is stored under `filename` exactly as an upload of
  the same bytes with that name.
- With it, the bytes must not contradict that type, judged by the same
  detection the `accept:` check uses. A type the detection recognizes by its
  bytes, such as `application/pdf`, `image/png` or `image/jpeg`, must match
  exactly, so an error page returned in place of the PDF is refused rather
  than stored as `F001.pdf`. For other types, such as `text/csv` or an
  Office document, the bytes only need to sniff as a generic type
  (`text/plain`, `application/zip` or `application/octet-stream`). The
  upload policy's own extension check still applies after that. The
  filename gets the type's extension when it has none, and an extension of
  another type is refused, as for `rela.attach_render`.
- The size limit is checked before anything else, so an oversized file is
  refused without touching the entity.

The call acts as the script's principal and runs the checks an upload runs:

- The principal must be able to read the entity and the property, and needs
  `update` on the entity and leave to change the property. A hidden or
  missing entity gets the same `not found` message.
- The size limit (`max_attachment_bytes` in `data-entry.yaml`), the
  property's `accept:` and `max:`, and the attachment scanner apply. On a
  property with `max: 1` the new file replaces the old one.
- The write is audited like an upload. `rela.bypass_acl` does not widen it.

The principal is the same as for `rela.attach_render`: the user in an
action, the `run_as` identity in a background automation, and the task's
identity in a schedule or a flow step. The file can be downloaded by
everyone who can read the entity.

`rela.attach_file` exists where `rela.attach_render` exists: in action
scripts, and in `rela-server` and the desktop app also in scheduled scripts,
flow steps and background automation actions, in single-project and tenant
mode. In other runtimes it returns `nil` and `"attach_file is not available
in this runtime"`. It is absent in a synchronous automation, in a document
render and in a validation rule. A declarative webhook runs no Lua; to
attach a file from one, let the webhook's write start a flow or a
background automation.

### Remove a file: `rela.detach_file`

`rela.detach_file` removes one file from a `file` property of one face. A
file property cannot be cleared with `rela.update_entity`; only the
attachment bindings and the attachments API change it. Use it, for
example, to drop a signed PDF from a draft that is being regenerated:

```lua
local removed, err = rela.detach_file{
  entity   = doc.id .. "@draft",  -- the face that holds the file
  property = "signed",            -- a `file` property of that entity
  filename = "signed.pdf",        -- optional when the property holds one file
}
if removed == nil then
  error("signed PDF not removed: " .. err)
end
```

On success it returns the name of the file it removed. A named file that
the face does not hold changes nothing and returns `""`. Without
`filename`, it removes the property's only file, and returns `nil` and a
message when the property holds no file or several. On a refusal or a
failure it returns `nil` and a message. A wrong argument, such as an
unknown option or a missing `entity`, raises an error.

For an entity with faces, `entity` must name the face, as in
`"DOC-1@draft"`. A bare id that could mean several faces is refused.
Faces can share a file: a copy from one face to another keeps both
pointing at the same stored bytes. Removing the file from one face leaves
it on the others, and the bytes are deleted only when no face references
them any more.

The call acts as the script's principal and runs the checks the HTTP
`DELETE` on an attachment runs: the principal must be able to read the
entity and the property, and needs `update` on the face and permission
to change the property. A hidden or missing entity gets the same `not found`
message. The write is audited as an update of the entity and runs its
`on: update` automations. `rela.bypass_acl` does not widen it.

`rela.detach_file` exists where `rela.attach_file` exists, and returns
`nil` and `"detach_file is not available in this runtime"` in the same
other runtimes. Inside a store transaction it raises an error.

### Append records: `rela.append_records`

`rela.append_records` appends rows to a record type (see [Records](records.md)).
Use it to store a measurement, such as a metric a scheduled task computes
each month:

```lua
local rows, err = rela.append_records("measurement", {
  { owner = "MET-1", fields = { value = "0.82" } },
  { owner = "MET-2", ts = "2026-11-01T00:00:00Z", fields = { value = 17 } },
})
if not rows then
  error("measurement not stored: " .. err)
end
```

Each row has an `owner`, the id of the entity that owns it, and `fields`.
`ts` is optional and is an RFC 3339 time; without it the row gets the time
of the append. Send a decimal as a string, such as `"0.82"`, so no precision
is lost. One call takes at most 1,000 rows, and they are stored together or
not at all.

On success it returns a list of `{id, owner, ts}`, one per row. On a
refusal or a failure, such as an owner the principal may not update or a
field the type does not declare, it returns `nil` and a message. A wrong
argument, such as a row without `owner` or an unknown key, raises an error.

The call acts as the script's principal and runs the check of
`POST /api/v1/_records/{type}`: every owner must be of the type's owner
type, and the principal must be able to update every face of it. An owner
none of whose faces the principal can read gets the same `not found` message
as a missing one. An owner with some readable faces and some it may not
update gets `forbidden`. `rela.bypass_acl` does not widen it. Record writes are not in the
audit log; each row stores who appended it.

`rela.append_records` exists in writer runtimes when the schema declares a
record type: in action scripts, scheduled scripts, flow steps, background
automation actions, `rela script` and MCP script runs. It is absent in a
synchronous automation, in a document render and in a validation rule, and
it raises an error when called inside a store transaction.

### Read records: `rela.list_records` and `rela.aggregate_records`

These two functions read rows of a record type (see [Records](records.md)).
They exist in every runtime that has a record service, readers included,
because they change nothing.

```lua
local page, err = rela.list_records("measurement", {
  owner = "MET-1", from = "2026-01-01T00:00:00Z", limit = 100,
})
if not page then error(err) end
for _, row in ipairs(page.records) do
  rela.output(row.ts .. " " .. row.fields.value)
end
-- page.next is the cursor for the next page: pass it as `after`.

local points = rela.aggregate_records("measurement", {
  owners = { "MET-1", "MET-2" }, field = "value", bucket = "month", per_owner = true,
})
```

`rela.list_records(type, opts)` needs `opts.owner`. The other options are
`from`, `to` (RFC 3339 times), `after` and `limit`. It returns
`{records = {...}, next = "..."}`, oldest first. A row has `id`, `type`,
`owner`, `ts`, `recorded_at`, `recorded_by`, `group`, `reverses`, `revision`
and `fields`. A decimal field is its exact text.

`rela.aggregate_records(type, opts)` takes `owner` or `owners` (leave both out
to fold every owner the script's principal may read), `field`, `bucket`
(`hour`, `day`, `week` or `month`), `per_owner`, `from` and `to`. It returns a
list of points with `count` and, when `field` is set, the exact decimal text
`sum`, `min`, `max`, `avg` and `latest`.

Both read as the script's principal, with the access rules of the HTTP API: an
owner the principal cannot read gets the same `not found` message as a missing
one, and an aggregate folds readable owners only. Refusals return `nil` and a
message. An unknown option or a wrongly typed one raises an error, so a
misspelled option cannot widen a read.

### Pile Functions

A pile is a personal, named stack of entities. The `rela.piles` functions
work on the piles of the user the script runs as.

| Function | Description | Returns |
|----------|-------------|---------|
| `rela.piles.add{pile=, entities=, owner=?, create=?}` | Put entities on top of a pile by name | number added |
| `rela.piles.remove{pile=, entities=}` | Take entities off one of your own piles | `true` |
| `rela.piles.list()` | Your piles, as `{id, name, icon, count}` | array |
| `rela.piles.items(name)` | The items of your pile, newest first, as `{id, face, address, type, title}` | array |

- `entities` is an array of addresses (`"TKT-1"`, `"POL-1@draft"`) or entity
  tables. Up to 500 per call.
- `add` resolves each entity like the other write functions. The script must
  be able to read it, and a bare id of a type with several readable faces
  raises an error that names the faces.
- `create` defaults to `true`: a missing pile is created.
- `pile` may be the key of a pile the schema declares, such as `"inbox"`. The
  key reaches that pile for every user; the pile is created on first use.
- `owner` puts the entities on another user's pile. It must be an existing
  entity of the ACL's `user_entity_type` (a person). The push is write-only:
  `add` then always returns `0`, and a missing pile (with `create = false`)
  is a silent no-op. Scheduled scripts run as a system identity and must
  pass `owner`.
- A push to another user's pile never removes their items. On a full pile it
  adds only as many entities as there is room for, the first ones first, and
  drops the rest. It creates a pile only while that user has fewer than 25
  piles; past that it is a silent no-op. The other 25 of the 50 piles are
  left for the user. Each such push is logged with the pushing user, the
  target user and the number of entities. The pile name is not logged.
- `remove` reads no graph. `ID@face` removes that face; a bare id removes
  every face of it that is on the pile. Ids not on the pile are ignored.
- `list` counts and `items` returns only the items the script can read.
- `add` and `remove` exist only on runtimes that may write.
- Where piles are not available, such as `rela script` on the command line,
  every function raises `piles are not available in this context`.

```lua
local ticket = rela.get_entity("TKT-12")
rela.piles.add{pile = "Review", entities = {ticket, "POL-1@draft"}}

for _, item in ipairs(rela.piles.items("Review")) do
  print(item.address, item.title)
end
```

### Sync connectors

A sync connector keeps an entity in step with its counterpart in another
system, such as a Basecamp to-do. It links the two with an
[`external_ref`](schema.md#external-refs) property declared `sync: true`,
and remembers the state of its last sync as the version tag
`sync/<system>`. Sync needs version history, so it runs on the SQLite and
PostgreSQL builds only. On any other build `rela.find_by_external_ref` for a
sync system and `rela.sync.merge` raise `sync needs version history`.

| Function | Description | Returns |
|----------|-------------|---------|
| `rela.find_by_external_ref(system, id)` | The entity holding this id | table or nil |
| `rela.sync.merge(base, ours, theirs, {fields = {...}})` | Three-way merge of one entity | table |
| `rela.sync.EMPTY` | Marks a cleared value | userdata |

**Writing a ref.** Only operator-authored scripts, data migrations and
imports may write an external ref: `rela.create_entity("ticket", {basecamp =
{id = "7012345", url = "https://..."}})`. The scripts that may are action
scripts, scheduled scripts, trigger scripts (inline and background) and
`rela script`. The data-entry app, the REST API, the MCP tools (including
`lua_eval` and `lua_run`) and a trigger's `set` or `create` output
refuse it. Run a connector as a scheduled task.

**Finding the entity.** `rela.find_by_external_ref` reads through the
script's own access rules. It returns nil when no entity it can read holds
the id, and also when the ref field is hidden from it. A nil answer
therefore does not mean the id is free: a create still checks every holder,
including ones the script cannot see and ones in the trash, and fails with
`must be unique`. It raises when two readable entities hold the id, and for
a system no type declares.

**Merging.** `rela.sync.merge` compares each field in `fields` across three
states: `base` (the entity at its last sync, from `rela.version_by_tag`, or
nil on the first sync), `ours` (from `rela.get_entity`) and `theirs`
(`{properties = {...}, content = "..."}`, from the other system). Name the
body `"content"`. For each field:

- ours equals theirs: `unchanged`;
- only they changed: the value is in `write`, or the body in `content`;
- only we changed: the value is in `push`;
- both changed, or there is no base: an entry in `conflicts`
  (`{field, base, ours, theirs}`).

A `type: rows` field merges row by row, matched on each row's `key` cell.
Set `key` on every `theirs` row as a string (`tostring(id)` for a numeric
id) of 1 to 64 letters, digits, `_` or `-`. Both systems must use the same
key for a row: store rela's key on the other system when you push a row
rela created, or keep a map between the two ids. Otherwise the next run
sees the pushed row removed under one key and added under another. A row
changed on one side only merges. A row changed on both sides, or changed on one side and removed
on the other, is a conflict with `row` set to its key; a nil side means the
row is absent there. In a conflict, `write` keeps our version of that row
and `push` keeps theirs, so neither edit is lost, while the other rows
still merge. Because each side can have changed different rows, a rows
field can be in both `write` and `push`: apply both. Do not move the sync
tag while `conflicts` is not empty: the conflicted row would then look
unchanged here and the next run would overwrite it. Row order is not
compared. Without a base, or when a side has a row without a valid key or
a repeated key, the field is compared as one value. Rows stored before row
keys existed have no key until a write changes the field, so such an entity
merges as one value until then.

The result also has `base_unknown` (no base given), `complete` (`theirs`
reported every field in `fields`) and `retag` (nothing to do, but the tag
should move to the current state). `retag` is true only for a complete
report.

**Rich text.** When the other system stores bodies as HTML, convert them
with `rela.md.from_html(html)` on the way in and `rela.md.to_html(markdown)`
on the way out. Both return the converted text and a boolean `lossy`. Both
sanitize with the same allowlist: paragraphs, headings, bold, italic,
strikethrough, lists, code, quotes, tables, rules and `http`, `https` and
`mailto` links. Other elements, such as images and attachments, are dropped
and their text kept, and `lossy` is true. Colors and other styling are
dropped without setting `lossy`.

`from_html` returns markdown that converts back to itself: the text does not
change again on the next round trip, so a merge settles. To get there it may
normalize the text once. Two adjacent lists become one list, and bold inside
a word next to punctuation becomes literal asterisks. The other system may
also store the HTML in its own form; the next pull then writes that form
into rela once. Do not push a body when `lossy` is true for the other
system's current HTML: the push would delete what rela could not represent.
The Basecamp example records such a body as a conflict instead. Either
function raises on input over 1 MiB or HTML nested too deeply to parse; call
it with `pcall` when one bad body must not stop a whole run.

Values compare by meaning for the property type: `3` and `"3"` are the same
integer, a date ignores a midnight time, a list ignores order, and a body
ignores line endings and trailing whitespace. So a value the other system
reformats does not echo back and forth.

In `theirs`, an absent field means "not reported" and is skipped. Use
`rela.sync.EMPTY` for a field the other system has cleared. Passing
`rela.sync.EMPTY` as a value to `rela.update_entity` clears the property,
so `write` can go straight into an update. A value that does not fit the
property type, an undeclared field, a `file` or `computed` property, and a
field hidden from the script all raise.

**Write tokens.** Pass `{token = true}` as the options of
`rela.create_entity` or `rela.update_entity` to get a third return value: a
token for the row they wrote, as the script sees it. An update with `expect`
returns one too. Without either option a write reads nothing extra. Pass the
token as `expect` to `rela.tag_version`. If someone edits the entity between
the write and the tag, the tag returns nil and `"conflict"`, and the edit
stays out of the base, so the next run finds it. When the row changed before
the token was taken, the token is `"stale"` and every tag with it conflicts.
If reading the token fails after the write committed, the write still
stands: the call returns the entity and a nil token and logs a warning, so
skip the tag and let the next run merge. `rela.update_entity(id, props,
content, {expect = token})` writes only while the script's read of the
entity still has that token, and otherwise returns nil and `"conflict"`
with nothing written. Tokens and `expect` need a runtime that can tag
versions (action, scheduled and background trigger scripts).

**The loop.** Run it as a scheduled task with its own `run_as` identity.
The order is load-bearing:

```lua
local FIELDS = {"title", "due", "done", "content"}

local function theirs_of(remote)
  return {
    properties = {
      title = remote.title,
      due = remote.due_on or rela.sync.EMPTY,
      done = remote.completed,
    },
    content = remote.description,
  }
end

-- One attempt. Returns "done", "conflict" or "retry".
local function sync_once(id, remote)
  local base = rela.version_by_tag(id, "sync/basecamp")
  local read_tok = rela.version_token(id)
  local ours = rela.get_entity(id)
  local r = rela.sync.merge(base, ours, theirs_of(remote), {fields = FIELDS})
  if #r.conflicts > 0 then
    return "conflict"                 -- leave the base where it is
  end

  local tok = read_tok
  if next(r.write) or r.content then
    local w, why, t = rela.update_entity(id, r.write, r.content, {expect = read_tok})
    if not w then return "retry" end  -- edited since we read it
    tok = t
  end
  if next(r.push) then
    -- Make the push conditional on the remote's version (ETag/If-Match or
    -- its own version field). An unconditional push overwrites an edit
    -- made there since we fetched it.
    if not push_to_basecamp(remote, r.push) then
      return "done"                   -- they changed it: the next run merges
    end
  end
  -- Move the base only after a complete report. A field the other
  -- system left out may hold a local edit that was never pushed.
  if r.complete and (next(r.write) or r.content or next(r.push) or r.retag) then
    if not tok then return "done" end -- no token: the next run merges
    local v = rela.tag_version(id, "sync/basecamp", {expect = tok})
    if not v then return "retry" end  -- someone wrote after us
  end
  return "done"
end

local function sync_one(remote)
  local e = rela.find_by_external_ref("basecamp", remote.id)
  if not e then
    local ok, created, _, tok = pcall(rela.create_entity, "ticket", {
      title = remote.title, due = remote.due_on, done = remote.completed,
      basecamp = {id = remote.id, url = remote.app_url},
    }, remote.description, nil, {token = true})
    if not ok then
      -- Most often "must be unique": an entity this connector cannot see
      -- already holds the id. Do not retry it.
      rela.output("basecamp " .. remote.id .. ": " .. tostring(created))
      return
    end
    if tok and rela.tag_version(created.id, "sync/basecamp", {expect = tok}) then
      return
    end
    -- A trigger rewrote the entity during the create. Merge it with no
    -- base below: a complete report that agrees retags with the read token.
    e = created
  end
  for _ = 1, 3 do
    local outcome = sync_once(e.id, remote)
    if outcome == "conflict" then
      rela.output(e.id .. ": conflicting edits; left for a person")
      return
    end
    if outcome == "done" then return end
  end
  rela.output(e.id .. ": still changing after 3 attempts; next run")
end
```

Five rules keep the loop from losing an edit:

1. Move the base only when there are no conflicts and the report was
   complete (`r.complete`). A tag over a conflict makes the next run read
   one side's change as the agreed state. A tag after a partial report
   absorbs a local edit to a field the other system did not report, and
   that edit is then never pushed. When every field is unchanged but the
   entity moved since the base (both sides made the same change), `retag`
   is true: tag with the read token.
2. Tag with the token of what the script wrote, or of what it read when it
   wrote nothing. Never take a fresh token after the fact, which would
   absorb an edit the merge never saw.
3. Write with `expect`. On `"conflict"`, read again and merge again, a fixed
   number of times. A trigger or background job can rewrite the entity
   right after the write, which makes the tag conflict too.
4. Treat a nil from `rela.find_by_external_ref` as "not visible", not as
   "free". A `must be unique` error on the create ends that item.
5. Let the connector's role read every type that declares the system, and
   the ref on each. Otherwise its lookups miss entities and its creates
   fail.

**Conflicts.** The merge resolves no conflict by itself. A common pattern:
the connector records the conflict on the entity (a property or a comment).
A person picks a side through an [action](data-entry.md#actions) that runs
as the connector's identity. The action writes or pushes the chosen value
and moves the tag.

**Access.** Run the connector as its own identity, `integration:<name>`,
set as `run_as` on its scheduled task and its background trigger script. No
person or API client can claim an `integration:` name, so its role is
reachable only from operator-authored config. Give that identity its own
role. It needs `read`, `create` and `update` on the synced types,
`visible:` on every synced field and the ref, and the permission
`tag:sync` to move `sync/...` tags:

```yaml
# acl.yaml
roles:
  basecamp-connector:
    read: [ticket]
    create: [ticket]
    update: [ticket]
    permissions: ["tag:sync"]
    visible:
      ticket:
        - field: title
        - field: due
        - field: done
        - field: basecamp
assignments:
  integration:basecamp: basecamp-connector
```

`examples/basecamp/` in the rela repository is a complete connector built
this way: one script for both directions, the schema, ACL and schedule
snippets, and a consent script for the first token.

### Elevated access — `rela.bypass_acl`

By default a trigger script's reads **and** writes are **ACL-checked
against the triggering principal** (the user whose write fired the
trigger). That is correct for most triggers. But some scripts enforce a
*system invariant* on behalf of a user who isn't authorized to act directly —
e.g. stamping `submitter --created-by--> ticket` on ticket create so the
submitter (and only they) can later read their own ticket, without the
submitter being able to write `person` relations themselves.

For those, `rela.bypass_acl(fn)` runs `fn` with a single argument `admin`: a
handle whose reads and writes **skip the ACL**. Elevation is scoped to the
closure and carried by the `admin` object — the ordinary `rela.*` bindings are
never elevated.

```lua
-- on ticket create: stamp the submitter as author, server-side, unforgeable
local me = rela.principal.user
rela.bypass_acl(function(admin)
  admin.create_relation(me, "created-by", entity.id)
end)
-- back to normal (gated) authority here
```

`admin` exposes:

| Method | Purpose |
|--------|---------|
| `admin.create_relation(from, type, to, opts?)` | Link, skipping the ACL deny |
| `admin.delete_relation(from, type, to, opts?)` | Unlink, skipping the ACL deny |
| `admin.delete_entity(id, cascade?)` | Remove, skipping the ACL deny |
| `admin.get_entity(id)` | Read **raw** — full properties, no redaction |
| `admin.list_entities(type, opts?)` | Up to `opts.limit` (at most 2000) entities of `type`, ungated; `opts.face` lists one face |
| `admin.get_relations(opts?)` | Up to `opts.limit` (at most 2000) matching edges, not peer-gated |

Both list reads take the same `limit` option as their gated counterparts.
`admin.list_entities` rejects unknown option keys, as `rela.list_entities`
does.

**Elevated reads return raw data.** `admin.get_entity` returns the entity with
all properties, including ones the triggering user cannot see; `list_entities`
returns rows the gated `rela.list_entities` would drop; `get_relations` returns
edges even when neither endpoint is visible to the caller. A half-elevated read
would be a confusing contract — the closure is the boundary.

Use them when a trigger script genuinely needs a whole-graph view, e.g. checking a
uniqueness invariant across entities the submitter cannot see:

```lua
rela.bypass_acl(function(admin)
  for _, t in ipairs(admin.list_entities("ticket")) do
    if t.properties.external_ref == entity.properties.external_ref
       and t.id ~= entity.id then
      error("duplicate external_ref: " .. t.id)
    end
  end
end)
```

Note the two reads differ deliberately in what a `nil` means:
`rela.get_entity` returns `nil` for "missing **or** hidden" (it stays
oracle-free), while `admin.get_entity` returns `nil` only for a genuine
miss. A store failure (backend down, driver error) **raises** rather than
returning `nil` — otherwise the uniqueness check above would read a
transient outage as "no duplicate" and admit one, silently violating the
invariant it exists to enforce. All three `admin` read methods raise on
store errors.

Mistyped filter options raise too: `admin.get_relations({from = 12345})` is
an error, not an unfiltered whole-graph dump. The gated `rela.get_relations`
applies the same rule, from the same code — the two cannot drift on what a
filter means.

**Operator opt-in is required.** `rela.bypass_acl` only exists when the
trigger's `script:` output sets `allow_acl_bypass:` in `flows.yaml` (an
operator-only file). Without it the function is absent and a script cannot
elevate:

```yaml
triggers:
  stamp-ticket-author:
    on: { entity: [ticket], created: true }
    outputs:
      - script:
          file: stamp-author.lua
          allow_acl_bypass: read+write
```

The value selects which capabilities the `admin` handle carries:

| Value | `admin` methods | Typical use |
|---|---|---|
| `read` | `get_entity`, `list_entities`, `get_relations` | aggregate over rows the caller cannot see |
| `write` | `create_relation`, `delete_relation`, `delete_entity` | enforce a system invariant |
| `read+write` | both | the general case |

Methods a value does not grant are **absent from the handle**, not present and
failing — so `admin.delete_entity` under `allow_acl_bypass: read` is `nil`, and
"this script cannot mutate" is structural rather than a promise.

The flag is a **rough guard for review, not a permission model**. Its job is to
tell whoever deploys the script whether its bypass block needs reading
carefully: no `allow_acl_bypass:` means the script can only do what the
invoking principal can, so the ACL already bounds it; a value means someone
should read that closure before it ships. The value says which *kind* of
scrutiny — is this reading data the principal cannot see, or writing past their
permissions? That is why it is not sliced by verb.

The code to read includes every `lib/` module the script requires, directly or
through other modules. A module can call `rela.bypass_acl` too, so a change to
a shared module changes what an elevated script does.

> **Migrating from the boolean.** `allow_acl_bypass: true` used to mean reads
> and writes. It is now **refused at load** with an error naming the
> replacement; run `rela migrate` to rewrite it to `read+write`. The boolean is
> not silently accepted on purpose: this field grants ACL bypass, and quietly
> mapping a legacy value to the broadest setting is the wrong default for a
> privilege field.

### Elevated updates in a data-entry action

A data-entry action that declares `allow_acl_bypass: write` and
`elevated_updates:` gets an `admin` handle with one method:

| Method | Purpose |
|--------|---------|
| `admin.update_entity(id, properties)` | Update the named properties, skipping the caller's row-level `update:` grant. Returns the entity and the validation warnings, like `rela.update_entity` |

The handle has no other methods. The update is limited to the types and
properties the action lists; anything else is refused and nothing is written.
The caller must be able to read the target, the client ceiling still
applies, and `rela.sync.EMPTY` clears a property. There is no content
argument and no options table. The script must check that the caller may
act on the entity, for example that the caller owns it and that it is in
the expected state. See "Elevated updates" in the data-entry guide for the
configuration.

### Elevated reads in a document render

A `documents:` entry may declare `allow_acl_bypass: read`, which lets its
script read entities the requesting principal cannot see. This exists for
reports that must compute over hidden rows — benchmarking a sales manager
against peers whose clients are invisible to them, say — which no `acl.yaml`
role can express, because granting enough to *compute* the benchmark grants
enough to *enumerate* the competitors.

```yaml
documents:
  sales_review:
    title: "Verkooprapportage"
    script: docs/sales_review.lua
    allow_acl_bypass: read
    permission: report:sales   # REQUIRED when elevated
```

Three rules, all enforced at config load:

- **Only `read`.** A render is served on a `GET`; `write` and `read+write` are
  a config error. Elevated writes there would not be idempotent (browsers
  prefetch, users refresh, the SPA retries) and would foreclose caching a
  principal-independent render, so they belong in a trigger script or a
  schedule. This prevents a render mutating *beyond* the caller's permissions;
  the ordinary gated `rela.*` write bindings remain available to a document
  script.
- **`permission:` is required.** Without it the render would serve whatever the
  script reads to every principal. This is the one place a document's
  `permission:` is mandatory — see `docs/data-entry.md`.
- **`script:` only.** A `command:` renderer is an external process that never
  receives the Lua bindings elevation unlocks.

**The script is trusted code.** `bypass_acl` hands it a raw reader and nothing
stops it printing what it reads, so `permission: report:sales` grants "may read
whatever this script reads", not "may view this report". Review the bypass
block before deploying — that review *is* the mitigation.

**Safety properties:**

- **Audited, not anonymous.** Every elevated write records an `acl-bypass`
  audit row carrying the **real** triggering principal (not a system user) plus
  `acl_bypass=true`, so "who caused this elevated write" is always answerable.
- **Elevated reads are audited too.** A closure that used any of the `admin`
  read methods emits one `acl-bypass-read` row naming the principal, the
  trigger, and which bindings were used. It is **one row per closure**, not
  per read — a single `admin.list_entities` can span the graph — and it
  deliberately records **no subject and no entity data**, since logging the
  read set would copy the very data the ACL protects into the audit log. The
  row is written even when the closure then raises, so failing is not a way to
  erase the evidence. Isolate them with `op == "acl-bypass-read"`.
- **No leak into nested cascades.** A cascade that an elevated write triggers
  runs with normal (gated) ACL authority — elevation does not propagate to
  descendant writes.
- **Closure-scoped.** After `fn` returns, `admin` is invalidated; stashing it in
  a global and calling it later raises — for reads as well as writes, so
  elevation cannot become a durable ungated handle.
- **Cannot forge identity.** `rela.principal` is read-only and the write
  attribution derives from the request context, never from the script.
- **Fails loudly, never silently degraded.** If a deployment grants elevated
  writes but no elevated read capability, the `admin` read methods **raise**
  rather than falling back to the caller's gated view. A closure that looked
  elevated but silently returned a partial graph would be worse than one that
  refuses.

### Schema Functions

| Function | Description | Returns |
|----------|-------------|---------|
| `rela.get_entity_types()` | Get all entity type definitions | table |
| `rela.get_relation_types()` | Get all relation type definitions | table |

### Output Functions

| Function | Description |
|----------|-------------|
| `rela.output(data)` | Output data as JSON to stdout |
| `rela.write_file(path, content)` | Write file to `output/` directory |

### Flow Functions

| Function | Description | Returns |
|----------|-------------|---------|
| `rela.flow.emit(screen)` | Present form, wait for user input | event table |

See [Interactive Flows](#interactive-flows) for detailed documentation.

### Utility Functions

| Function | Description | Returns |
|----------|-------------|---------|
| `rela.days_since(date)` | Days between date and today | number (-1 if invalid) |
| `rela.sort_entities(list, prop, dir?)` | Sort entities by property | sorted table |

### Date Functions

| Function | Description | Returns |
|----------|-------------|---------|
| `rela.date_add(date, offset)` | Add offset to date | date string |
| `rela.date_weekday(date)` | Get weekday name | lowercase string |
| `rela.date_next_weekday(date, day)` | Next occurrence of weekday after date | date string |
| `rela.rrule_next(rrule, after?)` | Next RRULE occurrence (default: after today) | date string or nil |

#### date_add

Add a duration offset to a date. Offsets use `Nd`, `Nw`, `Nm`, `Ny` format. Negative values
are supported.

```lua
rela.date_add("2025-01-15", "7d")   -- "2025-01-22"
rela.date_add("2025-01-15", "2w")   -- "2025-01-29"
rela.date_add("2025-01-15", "1m")   -- "2025-02-15"
rela.date_add("2025-01-15", "1y")   -- "2026-01-15"
rela.date_add("2025-01-15", "-3d")  -- "2025-01-12"
```

#### date_weekday

Returns the lowercase weekday name for a date.

```lua
rela.date_weekday("2025-01-06")  -- "monday"
```

#### date_next_weekday

Returns the next occurrence of the given weekday strictly after the date. If the date is
already that weekday, it advances to the following week.

```lua
rela.date_next_weekday("2025-01-06", "friday")  -- "2025-01-10"
rela.date_next_weekday("2025-01-06", "monday")  -- "2025-01-13" (not same day)
```

#### rrule_next

Computes the next occurrence of an iCal RRULE (RFC 5545) after a given date. If no `after`
date is provided, uses today. Returns `nil` if the rule has no more occurrences.

Accepts both `RRULE:FREQ=...` and bare `FREQ=...` formats. DTSTART may be a
`;DTSTART=` part or a separate `DTSTART:` line. A rule without DTSTART is
anchored at the `after` date. The result is always a later date than `after`.

**Important:** Rules with `INTERVAL` > 1 must include `DTSTART` to anchor the interval
cadence. Without it, the function raises an error.

```lua
-- Next Saturday
rela.rrule_next("FREQ=WEEKLY;BYDAY=SA;DTSTART=20250101T000000Z", "2025-01-06")
-- "2025-01-11"

-- 1st of each month
rela.rrule_next("FREQ=MONTHLY;BYMONTHDAY=1;DTSTART=20250101T000000Z", "2025-01-15")
-- "2025-02-01"

-- Last day of each month
rela.rrule_next("FREQ=MONTHLY;BYMONTHDAY=-1;DTSTART=20250101T000000Z", "2025-01-15")
-- "2025-01-31"

-- Every 2 weeks (INTERVAL > 1 requires DTSTART)
rela.rrule_next("FREQ=WEEKLY;INTERVAL=2;DTSTART=20250106T000000Z", "2025-01-06")
-- "2025-01-20"

-- 1st Saturday every 3 months (INTERVAL > 1 requires DTSTART)
rela.rrule_next("FREQ=MONTHLY;INTERVAL=3;BYDAY=1SA;DTSTART=20250101T000000Z", "2025-01-06")
-- "2025-04-05"

-- Uses today if no after date
rela.rrule_next("FREQ=DAILY")  -- tomorrow's date
```

### AI Functions

The `ai` module provides access to LLM providers (OpenAI, ollama, etc.) configured
via `.rela/ai.yaml`. These functions are available when AI is configured; otherwise
they return a `not_configured` error.

| Function | Description | Returns |
|----------|-------------|---------|
| `ai.chat(opts)` | Chat completion | (result_table, nil) or (nil, err_table) |
| `ai.complete(prompt)` | Single-message chat (convenience) | (string, nil) or (nil, err_table) |
| `ai.embed(input, opts?)` | Compute vector embeddings | (array_of_arrays, nil) or (nil, err_table) |

#### Configuration

Create `.rela/ai.yaml` (gitignored, per-user):

```yaml
base_url: http://127.0.0.1:11434/v1   # required
model: gemma3:12b                      # required, default chat model
embedding_model: nomic-embed-text      # optional, falls back to model
api_key_env: OPENAI_API_KEY            # optional, absent = no auth
timeout_seconds: 60                    # optional, default 30
```

`api_key_env` may not name a `REMOTE_CREDENTIAL_` variable: that credential
is only for `remotes.yaml`.

To have a model propose changes to one entity, you may not need a script. A
data-entry `llm:` action takes a prompt, the inputs to send and the outputs the
model may propose, and lets the user review the proposal before it is saved.
See "AI actions" in the data-entry guide.

#### ai.chat

Send a chat completion request with full control over messages, model, and parameters.

```lua
local result, err = ai.chat({
  messages = {
    {role = "system", content = "You are concise."},
    {role = "user",   content = "What is 2+2?"},
  },
  model = "gemma3:12b",   -- optional, falls back to config
  temperature = 0,        -- optional; 0 is distinct from unset
  max_tokens = 50,        -- optional
})
if err then
  print("Error: " .. err.kind .. ": " .. err.message)
else
  print(result.content)
  -- result also has: model, finish_reason, usage (sub-table)
end
```

#### ai.complete

Convenience wrapper: sends a single user message and returns just the content string.

```lua
local text, err = ai.complete("Summarize: " .. entity.content)
```

#### ai.embed

Compute vector embeddings for one or more texts. Always returns an array of arrays
(one vector per input), even for a single string input.

```lua
-- Single text
local vecs, err = ai.embed("hello world")
-- vecs[1] is the embedding vector (array of numbers)

-- Batch (one HTTP call for many texts, more efficient)
local vecs, err = ai.embed({"first", "second", "third"})
-- vecs[1], vecs[2], vecs[3] are the embedding vectors

-- Model override
local vecs, err = ai.embed("text", {model = "nomic-embed-text"})
```

**Limits:** Batch input is capped at 2048 texts. Empty strings and empty tables
raise a programming error.

#### Error Handling

AI functions return `(nil, err_table)` for expected runtime failures (network errors,
rate limits, missing config) instead of raising. This is a **deliberate deviation** from
other rela bindings — AI calls are network-bound and scripts should handle failure inline.

Programming errors (wrong argument types, empty messages) still raise via `error()`.

The error table has stable fields for branching:

| Field | Type | Description |
|-------|------|-------------|
| `kind` | string | Error category (see below) |
| `status` | number | HTTP status code (0 for non-HTTP errors) |
| `message` | string | Human-readable description |
| `retry_after` | number | Seconds to wait (for rate limits) |
| `details` | string | Underlying transport error (if any) |

| `err.kind` | When |
|---|---|
| `not_configured` | No `.rela/ai.yaml` or it failed to load |
| `auth` | API key missing/invalid; HTTP 401/403 |
| `bad_request` | HTTP 400/4xx; unknown model |
| `rate_limited` | HTTP 429; check `err.retry_after` |
| `server_error` | HTTP 5xx |
| `timeout` | Request exceeded deadline |
| `network` | DNS, connection refused, TLS |
| `bad_response` | Non-JSON, malformed response |

```lua
local result, err = ai.chat({messages = {{role="user", content="hi"}}})
if err then
  if err.kind == "rate_limited" then
    print("Rate limited, retry after " .. err.retry_after .. "s")
  elseif err.kind == "not_configured" then
    print("AI not configured — create .rela/ai.yaml")
  else
    print("AI error: " .. err.message)
  end
end
```

### HTTP Functions

The `http` module provides an HTTP client for calling external APIs. No
configuration is needed — unlike `ai.*`, the module works out of the box.

| Function | Description | Returns |
|----------|-------------|---------|
| `http.request(opts)` | Full request: url/method/headers/body/timeout | (response, nil) or (nil, err_table) |
| `http.get(url, opts?)` | GET convenience | (response, nil) or (nil, err_table) |
| `http.post(url, body, opts?)` | POST convenience | (response, nil) or (nil, err_table) |
| `http.put(url, body, opts?)` | PUT convenience | (response, nil) or (nil, err_table) |
| `http.patch(url, body, opts?)` | PATCH convenience | (response, nil) or (nil, err_table) |
| `http.delete(url, opts?)` | DELETE convenience | (response, nil) or (nil, err_table) |
| `http.encode_query(tbl)` | Form-encode a table as `a=1&b=x%20y` | string |

For request/response bodies, use `rela.json.encode` / `rela.json.decode` —
see [JSON Functions](#json-functions).

#### http.request

```lua
local resp, err = http.request({
  url     = "https://api.example.com/data",
  method  = "POST",                          -- optional, default GET
  headers = {["Content-Type"] = "application/json"},
  body    = rela.json.encode({key = "value"}),
  timeout = 10,                              -- optional, seconds
})
```

#### Form Encoding and Basic Auth

Not every API takes JSON. `form` builds a `multipart/form-data` body and
`basic_auth` sets an `Authorization: Basic` header:

```lua
local resp, err = http.request({
  url        = "https://api.mailgun.net/v3/mg.example.com/messages",
  method     = "POST",
  form       = {subject = "Hello", text = "hi"},
  basic_auth = {user = "api", pass = rela.secrets.mailgun_key},
})
```

`form` accepts two shapes. A map is what you usually want; parts are sorted by
name so the body is deterministic:

```lua
form = {subject = "Hello", text = "hi"}
```

An array of `{name, value}` pairs when you need a **repeated field name**,
which form encoding permits and a Lua map cannot express:

```lua
form = {
  {"to", "a@example.com"},
  {"to", "b@example.com"},
  {"subject", "Hello"},
}
```

Notes:

- `form` and `body` are **mutually exclusive** — setting both raises, rather
  than silently picking one and sending half of what you meant.
- The generated `Content-Type` (with its boundary) always wins over one you set
  in `headers`; a declared boundary that does not match the body is unparseable
  at the far end.
- Form values must be strings. Numbers raise — use `tostring()`, so which
  rendering you meant is explicit rather than a float-formatting accident.
- `basic_auth.user` is required; `basic_auth.pass` may be empty, for APIs that
  authenticate with a token as the username.
- Both are available on `http.request` and on every convenience method.

#### http.encode_query

`http.encode_query(tbl)` returns `tbl` as URL-encoded text, with the keys
sorted. Use it for a query string, or for an
`application/x-www-form-urlencoded` body, which is what OAuth token
endpoints and many older APIs expect. `form` above makes a multipart body
instead.

```lua
local url = "https://api.example.com/search?" ..
  http.encode_query({q = "open bugs", page = 2, tag = {"a", "b"}})
-- https://api.example.com/search?page=2&q=open+bugs&tag=a&tag=b
```

A value may be a string, number or boolean. An array value repeats the key.
A whole number is written without a decimal point. Any other value raises.

#### Response Shape

`resp` is a table:

| Field | Type | Description |
|-------|------|-------------|
| `status_code` | number | HTTP status (200, 404, etc.) |
| `status` | string | Status line ("200 OK") |
| `headers` | table | Lowercase keys, first-value-wins for multi-value headers |
| `body` | string | Response body (capped at 10 MiB) |
| `retry_after` | number | For a 429 or 503: the seconds the `Retry-After` header asks you to wait. Otherwise `0`. |

A 429 or 503 is a response, not an error. `retry_after` reads both forms of
the header, a number of seconds and an HTTP date. It is `0` when the header
is missing or unreadable, which means the server named no wait.

```lua
local resp, err = http.get(url)
if resp and resp.status_code == 429 then
  error("rate limited; retry after " .. resp.retry_after .. " s", 0)
end
```

#### Convenience Methods

```lua
local resp, err = http.get("https://api.example.com/users")
local resp, err = http.post(
    "https://api.example.com/items",
    rela.json.encode({name = "new item"}),
    {headers = {["Content-Type"] = "application/json"}}
)
```

#### Error Handling

HTTP functions follow the same `(nil, err_table)` convention as `ai.chat`.
The error table mirrors `ai.chat`'s shape (minus `status`, which always
absent on http errors — non-2xx responses come back as a normal response
table with `status_code` populated):

| Field | Type | Notes |
|-------|------|-------|
| `kind` | string | One of `timeout`, `canceled`, `network`, `bad_response`, `blocked` |
| `message` | string | Human-readable summary |
| `retry_after` | number | Always `0` on an error table. A rate limit is a response; see `resp.retry_after` above. |
| `details` | string | Unwrapped transport error (TLS cert, DNS record, etc.) when present |

| `err.kind` | When |
|---|---|
| `timeout` | Request or body read exceeded the deadline |
| `canceled` | Request was canceled (runtime shutting down) |
| `network` | DNS failure, connection refused, TLS error, generic body read error |
| `bad_response` | Response body exceeded the 10 MiB cap |
| `blocked` | The destination address policy refused the address (see below) |

Programming errors (missing URL, URL with userinfo, wrong argument types,
invalid HTTP method, non-positive timeout) raise Lua errors.

The `message` and `details` of a transport error never contain the request
URL's query string or fragment. A query often carries a credential, and the
message reaches script output, logs and the job queue.

#### Redirects

HTTP redirects are **not** followed automatically. The 3xx response is
returned directly so scripts can inspect the `Location` header and
follow redirects explicitly if needed.

#### Destination address policy

rela checks every connection `http.*` opens. The check runs on the IP
address the connection goes to, after DNS resolution. A host name is
judged by the address it resolves to at that moment, so a name that
later resolves to another address is judged again. A refused connection
returns `(nil, err)` with `err.kind == "blocked"` and the message
`http: destination address not allowed`. The message does not name the
resolved address.

Some addresses are always refused, in every mode:

- link-local addresses (`169.254.0.0/16`, `fe80::/10`), which include
  the cloud metadata service at `169.254.169.254`;
- the AWS IPv6 metadata address `fd00:ec2::254`;
- unspecified addresses (`0.0.0.0`, `::`), multicast and broadcast;
- the same addresses written in IPv4-mapped, NAT64 (`64:ff9b::/96` and
  the local-use `64:ff9b:1::/48`), IPv4-compatible (`::a.b.c.d`) or 6to4
  form.

No documented use of rela needs these. The metadata service hands out
cloud credentials, so a script must not reach it.

In tenant mode (`rela-server -tenant-mode`) the policy is strict. It
also refuses every address that is not public: loopback (`127.0.0.0/8`,
`::1`), private ranges (`10/8`, `172.16/12`, `192.168/16`, `fc00::/7`),
carrier-grade NAT (`100.64/10`) and the other special-purpose ranges.
In tenant mode many customers share one server, so a script must not
reach the server itself or the operator's internal network. The
operator can keep named destinations reachable with an allowlist of
address ranges (`10.1.0.0/16`) or `host:port` entries
(`idp.internal:8443`), given with `rela-server -lua-http-allow`. The allowlist never reopens an address that is
always refused. In strict mode the `HTTP_PROXY` and `HTTPS_PROXY`
environment variables are ignored, because a proxy would make the
connection on the script's behalf.

Outside tenant mode, localhost and private-network addresses stay
reachable. Scripts in a single-team deployment call local services and
internal APIs, and that is documented behaviour. If a proxy is set in
the environment, rela connects to the proxy, and the check applies to
the proxy's address only.

#### Security

`http.*` lets a Lua script make outbound requests from the machine rela
runs on. Outside tenant mode the address policy above blocks only the
link-local, metadata, multicast and similar addresses. URLs containing
embedded credentials (`http://user:pass@host/`) are rejected. Set the
`Authorization` header instead. Treat Lua scripts as trusted code.

### Crypto Functions

The `crypto` module provides hashing and encoding primitives. Always available,
no capability needed — nothing here reaches outside the process.

| Function | Description | Returns |
|----------|-------------|---------|
| `crypto.sha256_hex(data)` | SHA-256, lowercase hex | string |
| `crypto.hmac_sha256_base64(key, msg)` | HMAC-SHA256, standard base64 | string |
| `crypto.base64_encode(data)` | Standard base64, padded | string |
| `crypto.base64_decode(s)` | Decode base64 | (string, nil) or (nil, err_table) |

```lua
local encoded = crypto.base64_encode("foobar")     -- "Zm9vYmFy"
local decoded, err = crypto.base64_decode(encoded) -- "foobar", nil
```

Lua strings are byte strings, so binary data (an image, a signature) round-trips
intact.

`base64_decode` is the one function here that returns an **error pair** rather
than raising, because it is the one that takes untrusted input — an API
response, a header, a file. Malformed base64 from a remote is an expected
runtime condition a script must be able to branch on, not a programming error.
It accepts the padded, unpadded and URL-safe alphabets, since a script decoding
someone else's output does not get to choose which it receives. `base64_encode`
emits the padded standard alphabet only.

The other three raise on a wrong-type argument, as `rela.json.encode` does.

### Mail Functions

`mail.send` delivers a message through whichever transport the project
configured in `.rela/mail.yaml`. A script cannot reach a destination the
operator did not set up.

**`mail.send` requires the `mail` capability.** Like `http` and `ai`, it is not
granted by default — see [Capabilities](#capabilities--http-ai-mail-secrets-tokens-write_file)
below.

```yaml
# data-entry.yaml
actions:
  send_digest:
    script: digest.lua
    capabilities:
      mail: true
```

```lua
local ok, err = mail.send{
  to      = "alice@example.com",      -- or {"a@example.com", "b@example.com"}
  subject = "Report ready",
  html    = "<p>Done.</p>",
  text    = "Done.",
}
if not ok then
  print("mail failed: " .. err.kind .. ": " .. err.message)
end
```

Returns `(true, nil)` on success, `(nil, err_table)` on failure. The error
table has the same shape as `ai.*` and `http.*`:

| `err.kind` | When |
|---|---|
| `denied` | The script has no `mail` capability |
| `not_configured` | The project has no `.rela/mail.yaml` |
| `timeout` | The send exceeded its deadline or was canceled |
| `delivery_failed` | The transport rejected it or could not reach the server |

**The binding is always registered**, even without the capability and even when
mail is not configured. This is where `mail.send` differs from `http` and `ai`:
those are gated by *absence* — no grant, no global — whereas `mail` is always
present and refuses.

That is a difference in how the denial is *delivered*, not in whether one
happens. Two separate questions are at work:

- **May the script call it?** Always yes, so that `mail.send` can report what is
  actually wrong. "Attempt to call a nil value" cannot distinguish "mail is not
  configured" from "you were not granted mail", and both are things an operator
  needs told precisely. It also lets a script feature-detect:

  ```lua
  local ok, err = mail.send{...}
  if not ok and err.kind == "not_configured" then
    -- fall back to writing the report to disk
  end
  ```

- **May the script send?** Only with the `mail` capability. Without it the call
  returns `err.kind == "denied"` and nothing is handed to the transport.

`denied` takes precedence over `not_configured`: a script that was never
authorized to send is not told whether the deployment has mail configured, and
the operator debugging it is pointed at the `capabilities:` block rather than at
a `mail.yaml` that is perfectly fine.

A delivery failure **never raises**: a script that mails a summary at the end of
a run must not lose the run because the mail server was rebooting. Argument
errors do raise — a missing recipient is a bug in the script that no retry fixes.

`mail.render` builds the body parts for you, so you do not have to write email
HTML by hand:

```lua
local html, text = mail.render{
  subject  = "Wekelijks MT",
  lang     = "nl",                     -- optional BCP-47 tag
  intro    = "Automatisch samengesteld.",
  button   = { label = "Open het dashboard", url = "/" },  -- optional
  sections = {
    { title = "Open acties", columns = {"Taak", "Deadline"},
      rows = {{"Leveranciersbeoordeling", "2026-09-01"}},
      links = {"/entity/taak/TASK-DEMO"} },
    { title = "Toelichting", body = "Een **korte** toelichting." },
  },
  footer = "Automatisch verzonden.",
}
mail.send{to = "maaike@example.nl", subject = "Wekelijks MT", html = html, text = text}
```

It returns both parts, rendered through the same branded, client-tested template
the declarative digests use — table-based layout, inlined CSS, Outlook
fallbacks. `intro`/`body`/`footer` are markdown and are **sanitized**; `rows`
cells are escaped values, not markdown; row links and the `button` URL are
limited to `http(s)` or a `/`-relative path resolved against `base_url`. The
`button` is a link styled as a button, shown below the intro; its text part is
`label: URL`. The button and the top bar use the app's accent colour, and
`app.logo` shows as the logo (see [Branding](mail.md#branding)).

There is deliberately no `html` or `css` field: the sanitizing is the point.
`mail.render` needs no mail configuration (it only formats), and a malformed
call **raises**, since nothing here depends on the network.

See the [Outbound Mail](mail.md) guide for transports, including
`transport: script`, which lets you supply the provider mapping yourself.

### JSON Functions

The `rela.json` module provides JSON encode/decode helpers, usable in any
script (HTTP request bodies, flow scripts, document renderers, ad-hoc
transforms).

| Function | Description | Returns |
|----------|-------------|---------|
| `rela.json.encode(value)` | Lua value → JSON string | string (raises on bad input) |
| `rela.json.decode(string)` | JSON string → Lua value | (value, nil) or (nil, err_table) |

```lua
local json_str = rela.json.encode({name = "test", items = {1, 2, 3}})
local data, err = rela.json.decode('{"name":"test","count":42}')
```

**Array vs object encoding:** Tables with only consecutive integer keys
starting at 1 encode as JSON arrays. Tables with any string keys encode
as JSON objects.

`rela.json.decode` returns `(nil, err_table)` with `kind="bad_response"`
for invalid JSON — the same shape `http.*` produces — so existing
error-handling branches work unchanged.

#### JSON Conversion Limits

- **Empty tables encode as objects (`{}`), not arrays (`[]`).** Lua has
  no way to mark an empty table as array-shaped. If you need a JSON empty
  array, build the body server-side or include a placeholder element.
- **Cyclic tables** are encoded with the offending branch replaced by the
  string `"<cyclic reference>"` rather than crashing the runtime.
- **Decoded JSON deeper than 64 levels** is truncated with the sentinel
  string `"<max-depth>"` to prevent stack overflow from a hostile
  response.

### XML Functions

The `rela.xml` module decodes XML into plain tables. It is available in
every script, because it does no I/O.

| Function | Description | Returns |
|----------|-------------|---------|
| `rela.xml.decode(string)` | XML string → node table | (node, nil) or (nil, err_table) |
| `rela.xml.find(node, name[, ns])` | First child element named `name` | node or nil |
| `rela.xml.find_all(node, name[, ns])` | All child elements named `name` | list of nodes |
| `rela.xml.text(node)` | All text inside `node`, children included | string |

A node table has these fields. Empty fields are left out.

| Field | Content |
|-------|---------|
| `name` | Element name without prefix |
| `ns` | Namespace URI, not the prefix |
| `attrs` | Attribute values by name. An attribute with a namespace is keyed `"{uri}name"`. Namespace declarations (`xmlns`) are not included. |
| `children` | List of child element nodes |
| `text` | Text before the first child element |
| `tail` | Text after this element, before its next sibling |

`text` and `tail` together keep mixed content such as `two <b>bold</b>
tail` in order. Use `rela.xml.text(node)` when you only want the string.

```lua
local resp = assert(http.request({url = "https://example.org/status.xml"}))
local root, err = rela.xml.decode(resp.body)
if err then
    print("bad XML: " .. err.message)
    return
end
for _, svc in ipairs(rela.xml.find_all(root, "service")) do
    print(svc.attrs.name .. ": " .. rela.xml.text(svc))
end
```

#### XML Safety Limits

`rela.xml.decode` is built for untrusted input:

- It never processes a DTD and never loads an external entity, so XXE
  and "billion laughs" attacks fail. A `<!DOCTYPE>` is skipped. Using an
  entity declared there is an error.
- The standard XML entities and the HTML entities (`&nbsp;` and so on)
  are recognised.
- Input is refused above 10 MiB, 64 levels of nesting, 100 000 elements
  or 64 attributes on one element.
- Only UTF-8, US-ASCII, ISO-8859-1 and windows-1252 are accepted.
  ISO-8859-1 is read as windows-1252, as browsers do.

A refused or malformed document returns `(nil, err_table)` with
`kind="bad_response"`. When a limit refused it, `err.limit` names the
limit: `"bytes"`, `"depth"`, `"elements"`, `"attributes"` or `"charset"`.
`rela.feed.parse` adds `"items"` for a feed with more than 10 000 items.

### Feed Functions

`rela.feed.parse(string)` reads an RSS 2.0, RSS 1.0, Atom or JSON Feed
document and returns one shape for all four. XML feeds go through the
same limits as `rela.xml.decode`.

```lua
local resp = assert(http.request({url = "https://example.org/feed.atom"}))
local feed, err = rela.feed.parse(resp.body)
if err then
    print("feed error: " .. err.message)
    return
end
for _, item in ipairs(feed.items) do
    if item.id then
        print(item.id .. " " .. item.title)
    end
end
```

The feed table has `format` (`"rss"`, `"rdf"`, `"atom"` or `"json"`),
`title`, `link`, `description` and `items`. Each item has these fields:

| Field | Content |
|-------|---------|
| `id` | The feed's own id (`guid`, Atom `id`, JSON `id`), else the link. `nil` when the item has neither. |
| `title`, `link` | Strings, `""` when absent |
| `summary`, `content` | HTML strings, `""` when absent. Plain text is escaped, so both are always HTML. |
| `published`, `updated` | RFC 3339 times in UTC, or `nil` when absent or not readable |
| `published_raw`, `updated_raw` | The date text as the feed wrote it |
| `authors`, `categories` | Lists of strings |

`summary` and `content` come from the feed, so treat them as untrusted
HTML. Convert them with `rela.md.from_html` before you store them.

A date without a time zone is read as UTC. Numeric offsets and the zone
names from RFC 822 (`GMT`, `UT`, `EST`, `PDT` and so on) are understood.
A date with any other zone name is treated as unreadable, so `published`
is `nil` and only `published_raw` is set.

### Context

| Variable | Description |
|----------|-------------|
| `rela.project_root` | Absolute path to project root |
| `rela.args` | Script arguments (table) |
| `rela.today` | Current date as "YYYY-MM-DD", in the server's local time zone |
| `rela.now` | Current time as an RFC 3339 timestamp in UTC with second precision, such as `"2026-11-06T14:30:15Z"` |
| `rela.now_unix` | Current time as Unix seconds |
| `rela.params` | Action script parameters (table, static string-valued map from data-entry config) |
| `rela.secrets` | Per-script secrets (table, from `.rela/secrets.yaml`) |
| `rela.request` | Present **only** for a request-scoped action (an action with a `request:` block). Read-only `{method, path, content_type, raw, body, query, headers}` — see [Request-scoped actions](data-entry.md#request-scoped-actions). `headers` holds only the names the action allowlisted; credentials and proxy-asserted identity headers are refused at config load. `nil` everywhere else, so `if rela.request then` is the test. |
| `rela.principal` | Read-only `{user, tool}` — the identity this runtime runs as (the request principal, e.g. from `X-Rela-User`). Use it in trigger scripts to attribute relations to the acting user, e.g. stamping a `created-by` edge from the submitter. Unstamped/CLI contexts read `{user="unknown", tool="unknown"}`. The table is frozen: assigning to it raises. It only *reads* identity — audit attribution is always derived from the request context inside the write bindings, never from this table, so it is not a spoofing vector. |
| `rela.cache` | Process-wide memoization cache namespaced per script (see [Cache](#cache)) |
| `rela.mode` | Set to `"document"` when rendering a data-entry document; `nil` otherwise (see [Document Mode](#document-mode)) |
| `rela.document` | Present only in document mode; holds `{id, entry_id}` (see [Document Mode](#document-mode)) |

The three time values come from one clock reading, taken when the runtime
starts. They do not advance while the script runs. `rela.now` is in UTC, so
just after local midnight its date part can be one day behind `rela.today`.
The date helpers accept it: `rela.date_add(rela.now, "1d")` adds a day to its
UTC date and returns a date without a time.

### Document Mode

When a data-entry document is configured with `script:` (see
[Documents in the data-entry guide](data-entry.md#documents)), the
script runs in a specialized mode with extra context exposed:

| Variable                 | Meaning |
|--------------------------|---------|
| `rela.mode`              | `"document"` in this context; absent elsewhere |
| `rela.document.id`       | The key under `documents:` in `data-entry.yaml` |
| `rela.document.entry_id` | The address of the entity being rendered: its ID, or `ID@face` for a type that declares faces. Pass it to `rela.get_entity` to read that face. |

**List renders** (a `lists.<id>.export_render` view export, see
[Transforms](transforms.md#custom-per-list-rendering)) run in the
same document mode — `rela.mode` is `"document"` there too — with the row set
added and `entry_id` **absent**, since a list has no entry entity:

| Variable                    | Meaning |
|-----------------------------|---------|
| `rela.document.list_id`     | The key under `lists:` being exported |
| `rela.document.entity_type` | The list's entity type |
| `rela.document.rows()`      | Iterator over the resolved rows |
| `rela.document.row(i)`      | One row by 1-based index, or `nil` |
| `rela.document.count`       | Rows this render can see |
| `rela.document.total`       | Rows before the export cap |
| `rela.document.truncated`   | Whether the cap applied |
| `rela.document.query`       | Read-only `{q, filters, sort}` |

Branch on `rela.document.list_id` (or `rows`) to tell the two apart. The rows
are handed in already resolved and gated; don't re-derive them with
`rela.list_entities`, or the export stops matching the list the user was
looking at.

The script's stdout is captured and used as the rendered document's
markdown (which is then converted to HTML). Use `print()` to produce
output.

```lua
-- scripts/docs/release_notes.lua
local entry = rela.get_entity(rela.document.entry_id)
print("# " .. (entry.properties.title or entry.id))
```

**`rela.output` in document mode** emits a warning line into the
captured stdout (and thus into the rendered document) instead of
writing JSON — captured stdout is the document body, so a raw JSON
payload in the middle of markdown is almost always a mistake.

**Cache policy**: `rela.cache.memoize` is namespaced by the script path,
not by the document config. Two `documents:` entries that share one
`.lua` file share a cache namespace — usually what you want (a helper
script caches work across all its callers). If you need doc-scoped
keys, include `rela.document.id` in your cache key explicitly.

### Capabilities — `http`, `ai`, `mail`, `secrets`, `tokens`, `write_file`

Six things a script can reach are **not** granted by default: outbound HTTP,
the AI provider, outbound mail, named secrets, OAuth access tokens (see
[OAuth Tokens](#oauth-tokens)), and `rela.write_file`.

For `http`, `ai`, `secrets` and `write_file`, a script that has not been granted
one does not merely fail the call — the binding is **absent**, so you get
`attempt to index a nil value (global 'http')`.

`mail` is the exception: the binding stays present and `mail.send` returns
`err.kind == "denied"`. The denial is just as complete — nothing reaches the
transport — but the error can name the missing grant, which "attempt to call a
nil value" cannot. See [Mail Functions](#mail-functions) above.

Declare what a script needs with a `capabilities:` block next to its `script:`
reference:

```yaml
# data-entry.yaml
actions:
  notify_slack:
    script: notify.lua
    capabilities:
      http: true
      secrets: [slack_webhook_url]
```

The same block works on `documents:` entries, trigger `script:` outputs in
`flows.yaml`, and tasks in `schedules.yaml`.

**`secrets:` is a list of key names, not a boolean.** This is the point of the
feature: an action that needs one Slack webhook does not also receive your
database DSN and every other API key in `.rela/secrets.yaml`. A key you did not
name is absent from `rela.secrets`, so a typo shows up as a `nil` at the use
site rather than as a silently-empty credential sent to an upstream.

Why closed by default: a script holding `secrets` **and** an outbound channel
can read a credential and send it anywhere in two calls. That combination used
to be granted to *every* script on every surface — including read-only document
renders and validation rules, which cannot even write to the graph. Requiring
the grant means the capability appears only where an operator wrote it down.

`mail` is gated for the same reason and joined this list later: `mail.send` is
an outbound channel too, so pairing it with `secrets` exfiltrates a credential
just as `http` does, and for a while it was the one such channel that needed no
grant at all.

The asymmetry that makes this worth a config key: an unexpected `mail: true` on
a 500-line script **stands out** in a file an operator reviews. The same reach,
written as one line in the middle of that script, does not.

Two surfaces differ, both deliberately:

- **`rela script` / `rela flow` / the docs build** grant everything except
  the secrets no script may read (`token_key` and `remote_credential.*`;
  see [Secrets](#secrets)). These run from your shell, where you already
  have the project directory and can read `.rela/secrets.yaml` yourself.
- **MCP `lua_eval` / `lua_run`** grant nothing, and there is no way to change
  that from config. The code (or the choice of file) comes from an MCP client,
  which is the least appropriate place to pair arbitrary code with your secrets.

### Secrets

Scripts can access secrets (API keys, tokens, passwords) via the `rela.secrets` table.
Secrets are loaded from `.rela/secrets.yaml`, which lives inside the gitignored `.rela/`
directory.

A script only sees the keys its `capabilities.secrets` list names (see
[Capabilities](#capabilities--http-ai-mail-secrets-tokens-write_file) above); everything
below describes how the *values* are resolved once a key has been granted.

In tenant mode the secrets are withheld unless the operator shares them
(see [server-security.md](server-security.md#operator-secrets-and-ai)).
Then every index of `rela.secrets` raises an error, so
`rela.secrets.x or "default"` fails rather than taking the default, and
`pairs(rela.secrets)` yields nothing. `ai.*` returns `nil` and an error
of kind `not_configured` instead of raising.

Two kinds of secret are never given to a script, not even one granted every
secret: `token_key` (see [OAuth Tokens](#oauth-tokens)) and any name that starts with
`remote_credential.`, which holds a credential for another server (see
`rela reconcile diff --token-secret` in the CLI reference). A
`capabilities.secrets` list that names one fails to load.

#### Configuration

Create `.rela/secrets.yaml` in your project:

```yaml
# Global secrets — available to all scripts
jira_api_key: sk-abc123
deploy_endpoint: https://deploy.example.com

# Per-script overrides (merged on top of global)
overrides:
  reports/sync.lua:
    jira_api_key: sk-different-key
    extra_token: tok-xyz
```

- Top-level keys are **global** and available to every script
- Keys under `overrides.<script-path>` apply only to that script and override globals
- All values are plain strings

**Keep the file readable only by its owner:**

```bash
chmod 700 .rela
chmod 600 .rela/secrets.yaml
```

Both matter. `rela init` creates `.rela/` as `0755`, so tightening the file
alone still leaves the directory listable — and a group-writable parent would
let another user replace `secrets.yaml` outright.

rela does not create the secrets file, so its permissions are whatever your
editor and umask produced. When it is group- or world-readable, rela logs a
warning naming the path and mode and loads it anyway — failing closed would
break a working deployment on upgrade. The warning repeats only if the mode
changes, so a fixed-then-regressed file is reported again rather than silently
passing. It never echoes a key name or value.

The check covers the file, not the directory: `chmod 700 .rela` is on you.

#### systemd credentials

On a server, prefer systemd's credential mechanism over a file in the project.
rela reads `$CREDENTIALS_DIRECTORY` when systemd passes a credential whose name
matches the project. Ask rela for the name rather than deriving it:

```bash
$ rela secrets credential-name
rela-secrets-acme-6e0bff4c
```

The name is `rela-secrets-<project>-<hash>`: the readable directory name so you
can tell which unit-file line belongs to which project, plus a short hash of the
project's absolute path so two projects that happen to share a directory name
never resolve to the same credential.

```ini
[Service]
LoadCredentialEncrypted=rela-secrets-acme-6e0bff4c:/etc/rela/acme-secrets.cred
```

Encrypt the file with `systemd-creds` before deploying it:

```bash
systemd-creds encrypt --name=rela-secrets-acme-6e0bff4c secrets.yaml /etc/rela/acme-secrets.cred
```

The credential has the same YAML format as `secrets.yaml`. Why this is better
than a plaintext file or an environment variable:

- It is decrypted into a per-service tmpfs at mode `0400`, owned by the service
  user — never written to persistent storage in the clear.
- It is **not inherited by child processes**, unlike an environment variable.
  That matters because rela runs external converters for attachments and view
  exports; those inherit rela's environment but cannot see a credential.
- `systemd-creds` can bind the encryption key to the host TPM, so the file on
  disk is useless if copied elsewhere.

The credential name is per-project deliberately: `$CREDENTIALS_DIRECTORY` is
process-global, so a single shared name would hand one project's secrets to
every other project served by the same process.

The name changes if you move the project directory, since it includes a hash of
the absolute path. Re-run `rela secrets credential-name` and update the unit
file after a move.

When systemd passes a credential for the project it wins over
`.rela/secrets.yaml`. Otherwise rela falls back to the project file — including
when the unit loads other, unrelated credentials.

#### Usage in Lua

```lua
-- Access a secret
local key = rela.secrets.api_key

-- Check if a secret is configured
if rela.secrets.api_key then
    -- use it
else
    error("api_key not configured in .rela/secrets.yaml")
end
```

#### Resolution order

When a script runs, its `rela.secrets` table is built by:

1. Starting with all global (top-level) values
2. Merging any per-script overrides on top

If `.rela/secrets.yaml` does not exist, `rela.secrets` is an empty table (no error).

#### Security notes

- `.rela/` is gitignored by convention — secrets are not committed to version control
- Treat Lua scripts as trusted code: any script can read all secrets available to it
- For shared projects, each contributor maintains their own `.rela/secrets.yaml`

### OAuth Tokens

A connector that calls an OAuth 2 API needs an access token, which expires
within hours, and a refresh token to get the next one. rela keeps both. The
script asks for an access token by connection name and never sees the
refresh token or the client secret.

| Function | Description | Returns |
|----------|-------------|---------|
| `rela.oauth.access_token(name)` | A current access token, refreshed when it is about to expire | (token, nil) or (nil, err_table) |
| `rela.oauth.invalidate(name, rejected)` | Report that the API answered 401 for `rejected` | (true, nil) or (nil, err_table) |

```lua
local token, err = rela.oauth.access_token("basecamp")
if not token then error(err.kind .. ": " .. err.message, 0) end
local resp = http.get(url, {headers = {Authorization = "Bearer " .. token}})
if resp and resp.status_code == 401 then
  rela.oauth.invalidate("basecamp", token)
  -- ask for a new token and try once more
end
```

`invalidate` clears the stored access token only if it is still the one
you name. When two scripts both get a 401, the second does not throw away
the fresh token the first one caused.

**Grant.** A script reaches only the connections its `capabilities.tokens`
lists. `rela.oauth` exists only when that list is not empty:

```yaml
# schedules.yaml
tasks:
  - name: basecamp-pull
    script: basecamp.lua
    every: 5m
    run_as: integration:basecamp
    capabilities: {http: true, tokens: [basecamp]}
```

`tokens:` works on scheduled tasks, data-entry actions and background
trigger scripts. It is refused on an inline trigger script,
because a refresh is slow network I/O inside the save, and on a document,
because a render is a GET. Calling `rela.oauth` inside a store transaction
raises for the same reason. `rela script` and `rela flow` reach every
connection; the docs build reaches none.

**Errors.** `err.kind` is one of:

| `err.kind` | When |
|---|---|
| `denied` | `capabilities.tokens` does not list the connection |
| `not_configured` | No token store, the connection is not in `connections.yaml`, or no token is stored |
| `needs_consent` | The provider refused the refresh token. Run the consent flow and store a new token. |
| `error` | Anything else, such as the provider being unreachable |

**Connections.** `connections.yaml` in the project root says how to refresh
each connection. The client id and secret are secret names, read from
`.rela/secrets.yaml`:

```yaml
connections:
  basecamp:
    token_url: https://launchpad.37signals.com/authorization/token
    client_id_secret: basecamp_client_id
    client_secret_secret: basecamp_client_secret
    style: launchpad          # or rfc6749, the standard form
    user_agent: "my-connector (ops@example.com)"
```

A connection name is 1 to 63 lowercase letters, digits, `_` or `-`.
`token_url` must be https, except to a loopback address.

**Where tokens are kept.**

| Setup | Token store |
|---|---|
| SQLite build | `rela.db`, sealed with the `token_key` secret |
| PostgreSQL build | the tenant's schema, sealed with `token_key`. Every server process shares it, and only one refreshes a connection at a time. |
| Desktop app | the OS keychain, beside the project's secrets |
| File or memory backend | none; `rela.oauth` reports `not_configured` |

The desktop app keeps tokens only in the keychain. The `rela` command line
and `rela-server` keep them only in `rela.db` (or the PostgreSQL schema).
Neither reads the other's store, so moving a project between the desktop
app and the command line or a server means setting the token again.

`token_key` is 32 random bytes in base64 (`openssl rand -base64 32`), set in
the global secrets or the `RELA_TOKEN_KEY` environment variable. No Lua
script or child process can read it, not even a script granted every
secret. Keep a copy: a token sealed with a lost key cannot be read.

Store the first token with `rela token set <name>` (see the
[CLI reference](cli-reference.md#rela-token)) or, in the desktop app, under
Settings, Connections.

### Cache

Scripts can memoize expensive computations (AI calls, graph traversals, property
lookups) via the `rela.cache` module. The cache is in-memory, process-wide, and
**namespaced per script path** so two scripts that happen to use the same key
do not collide.

#### API

```lua
-- Fetch a cached value, or nil on miss/expiry.
local v = rela.cache.get("my-key")

-- Store a value. nil deletes the entry. ttl defaults to 1 hour.
rela.cache.set("my-key", value, {ttl = 3600})

-- Get-or-compute: on miss, call fn(), store and return all its
-- return values; on hit, return the cached values without calling fn.
local result = rela.cache.memoize("expensive-" .. entity.id, function()
    return do_expensive_work(entity)
end, {ttl = 86400})
```

#### Options

| Option | Applies to | Default | Meaning |
|--------|------------|---------|---------|
| `ttl` | `set`, `memoize` | 3600 (1h) | Seconds until expiry. 0 or negative = no expiry |
| `bypass` | `memoize` only | false | Skip the read, always call fn and write |

`get` takes no options. Unknown option keys raise a Lua error, so typos like
`{refersh = true}` surface loudly instead of being silently dropped.

#### Multi-return values

`memoize`'s `fn` may return multiple values; `rela.cache` stores and re-emits
all of them. This matches the `(result, err)` convention used by `ai.chat`:

```lua
local resp, err = rela.cache.memoize("summary:" .. id, function()
    return ai.complete("Summarize: " .. content)
end)
if err then error(err.message) end
```

#### Caveat: nested `set` on the same key

If `fn` inside `memoize("k", fn)` itself writes to the same key via
`rela.cache.set("k", ...)`, that write is silently overwritten when
`memoize` stores `fn`'s return values. Use a different key for
side-channel writes:

```lua
rela.cache.memoize("result:" .. id, function()
    local aux = compute_aux()
    rela.cache.set("result:" .. id .. ":aux", aux)  -- different key; survives
    return compute_main(aux)
end)
```

#### Limits

- Keys are Lua strings, ≤ 512 bytes
- Values must be plain data (strings, numbers, booleans, nested tables);
  functions, userdata, and coroutines are rejected at `set` time with an
  error naming the offending type
- The cache is capped globally at 10,000 entries across all namespaces;
  when the cap is reached, the least-recently-accessed entry is evicted
  on the next write

#### Scope

- The cache is in-memory and shared across all Lua runtimes within a single
  `rela` process. Scheduled tasks running in the same `rela scheduler` process
  reuse cache state across their repeat invocations; HTTP action scripts on the
  same `rela-server` share state across requests
- Each new `rela` invocation starts with an empty cache — nothing is persisted
  to disk. A one-shot `rela script` run gets no cross-invocation reuse
- `rela.cache.*` is **not available** in inline/eval contexts (`rela mcp`'s
  `lua_eval`) — calling it raises `cache: not available in inline/eval contexts`.
  This prevents accidental cross-session bleed where two sessions would share a
  nameless namespace

#### Numeric precision

Lua numbers are 64-bit floats. Integer IDs larger than 2^53 cannot round-trip
through any Lua value — this is a Lua limitation, not a cache one, but worth
keeping in mind if you cache things keyed by raw integer IDs.

### Markdown AST

The `rela.md` module exposes a markdown AST API for parsing and rendering
content. The AST is structure-preserving: links, code spans, raw HTML,
images, autolinks, line breaks, multi-paragraph blockquotes, and
multi-block list items all keep their structure on the Lua side.
Flattening to plain strings happens at render time and in helper APIs
(`headers`, `first_paragraph`, the public `flatten`), never at parse
time.

Use `rela.md.parse(content)` to turn a markdown string into an AST table
and `rela.md.render(ast)` to serialize it back. The pair is a fixed point
on a representative corpus of GFM input.

#### Block node shapes

```lua
-- Inline-bearing leaves carry an `inlines` array.
{ type = "paragraph", inlines = { ... } }
{ type = "heading",   level = 2, inlines = { ... } }

-- Block containers carry `children` (an array of block nodes).
{ type = "blockquote", children = { ... } }

-- Lists hold items; each item is one of:
--   * a string (a plain item containing only text)
--   * a table with `inlines` (single-paragraph item with formatting)
--   * a table with `children` (multi-block item; e.g. an item
--     containing a fenced code block or nested list)
--   * a task table with `task=true`, `checked=<bool>`, and either
--     `inlines` or `children` per the same rules above
{ type = "list", ordered = false, items = { ... } }

-- Tables: each cell is an `inlines` array (link/code/raw HTML inside
-- a cell round-trips correctly).
{ type = "table",
  header = { cell, cell, ... },              -- each cell is an inlines array
  rows   = { { cell, cell }, ... },
  alignments = { "left", "center", "right" } }

-- Leaves that don't carry inline content keep a `content: string`.
{ type = "code_block", language = "go", content = "fmt.Println()" }
{ type = "thematic_break" }
{ type = "raw", content = "<unknown block>" }
```

#### Inline node shapes

```lua
-- Leaves with a `text` field:
{ type = "text",         text = "hello" }
{ type = "code_span",    text = "x = 1" }
{ type = "raw_html",     text = "<br>" }
{ type = "soft_break" }                   -- a soft line break in the source
{ type = "hard_break" }                   -- two-trailing-space line break

-- Autolinks have a `url` (no inner text):
{ type = "autolink",     url  = "https://example.com" }

-- Containers wrap further inlines:
{ type = "emphasis",     inlines = { ... } }   -- *text*
{ type = "strong",       inlines = { ... } }   -- **text**
{ type = "strikethrough",inlines = { ... } }   -- ~~text~~
{ type = "link",         url  = "/x", title = nil, inlines = { ... } }

-- Images store alt content as a separate inlines array (preserves
-- formatting inside `![**bold**](url)`):
{ type = "image",        url, title = nil, alt_inlines = { ... } }
```

#### Constructors

Block constructors accept either a string (auto-wrapped to a single text
leaf) or an inlines/children table:

```lua
rela.md.paragraph("hello")
rela.md.paragraph({rela.md.text("see "), rela.md.link_inline("docs", "/x")})
rela.md.heading(2, "Section")
rela.md.heading(2, {rela.md.text("Section "), rela.md.code_span("X")})
rela.md.blockquote("a single paragraph")
rela.md.blockquote({rela.md.paragraph("p1"), rela.md.paragraph("p2")})
```

Inline constructors:

```lua
rela.md.text(s)                              -- {type="text", text=s}
rela.md.code_span(s)                         -- {type="code_span", text=s}
rela.md.raw_html(s)                          -- {type="raw_html", text=s}
rela.md.link_inline(text_or_inlines, url, title?)
                                             -- {type="link", url, [title], inlines={...}}
```

`rela.md.link_inline` is distinct from `rela.md.link(text, url) → string`,
which predates the inline AST and is still available for scripts that
build markdown by string concatenation.

#### Flattening to text

When you want a plain string instead of an inline tree, call
`rela.md.flatten(inlines)`. It applies a conservative policy:

- **Strikethrough** (`~~...~~`) — preserved as `~~text~~`. The
  checklist-validation layer treats strikethrough as the "skip" marker.
- **Code spans** (`` `...` ``) — preserved with their backticks.
- **Raw HTML** — preserved verbatim.
- **Autolinks** — render as the URL.
- **Soft and hard breaks** — render as a single space (matching the
  pre-refactor flat-text behaviour).
- **Emphasis, strong, link** — wrapper dropped, only the inner content
  is kept (so `[See docs](url)` flattens to `See docs`).
- **Images** — render as the flattened alt content (no URL).

`rela.md.headers(ast)` and `rela.md.first_paragraph(ast)` use this
policy automatically, so existing scripts that read `header.title` or
the first-paragraph string see no behaviour change for typical content.

#### Worked example: reading and mutating a checklist

```lua
local ticket = rela.get_entity("TKT-001")
local ast = rela.md.parse(ticket.content)

for _, node in ipairs(ast) do
    if node.type == "list" then
        for _, item in ipairs(node.items) do
            if type(item) == "table" and item.task then
                local label = rela.md.flatten(item.inlines)
                if label == "implement" then
                    item.checked = true
                end
            end
        end
    end
end

rela.update_entity("TKT-001", {}, rela.md.render(ast))
```

#### Limitations

- **Mixed lists.** A list mixing task and plain items may not be
  symmetrically re-parseable: only items that carry their own
  checkbox in the source are classified as task items on parse, but
  the renderer always emits checkbox syntax for items with
  `task = true`.
- **Sparse item tables.** Scripts that delete items via
  `items[i] = nil` will get a compact rendering (the renderer skips
  `nil` holes), but they should compact the table explicitly if they
  rely on `#items` afterwards — Lua's length operator returns a
  "border", not a count.
- **Performance.** Parsing now allocates a Lua table per inline node.
  On a kitchen-sink fixture this is ~2.5–3× the allocations of the
  pre-refactor flat-string representation. For real-world content
  (mostly plain prose) the gap is smaller. If a hot-path script feels
  slow, consider parsing once and reusing the AST.

### Resolving Entity-ID References

When a Lua script composes a document from one or more entities, the
body text often mentions other entities by ID. Two helpers turn those
mentions into proper markdown links:

- `rela.md.resolve_refs(ast, replacements) → ast` — walks the AST and
  rewrites entity-ID code spans to caller-supplied markdown.
- `rela.md.entity_refs(opts?) → table` — builds the `replacements` map
  for the common case of "link every entity (or every entity of these
  types)".

#### The matching rule: code spans only

The matcher targets **code spans** whose entire content is an entity
ID. A code span is the GFM inline form `` `TKT-1` `` (backticks). Bare
prose mentions like `see TKT-1 here` are left untouched — the
ambiguous-boundary problem in prose is hard, and authors already use
backticks to flag identifiers in entity bodies. Opt in to a link by
writing the ID as a code span; leave the backticks off and it stays
text.

This rule means:

- `` see `TKT-1` here `` → `see [Title](#anchor) here`
- `see TKT-1 here` → unchanged (no opt-in)
- ` ```fenced\n`TKT-1`\n``` ` → unchanged (code blocks are skipped)
- `` see [`TKT-1`](url) `` → the code span inside the link is
  rewritten; the surrounding link wrapper stays
- `` see [TKT-1](url) `` → unchanged (only code spans are matched)
- `` `TKT-99` `` (not in map) → unchanged

#### `rela.md.entity_refs(opts?)`

Returns a `{[id] = "<markdown>"}` table covering some or all entities
in the project. Pass the result to `resolve_refs`.

Options (all optional):

- `content`: a markdown string. Only the ids it mentions in code
  spans are read, by the rule `resolve_refs` uses. This is the cheap
  form: pass the body you are about to resolve.
- `ids`: a list of entity ids to read. Use `ids` or `content`, not
  both. An id that is not well formed, such as an address with `@`,
  raises an error.
- `types`: list of entity-type names to include. Unknown names raise
  an error. Default: every entity type in the schema. With `ids`
  or `content`, it filters the ids read.
- `limit`: the most entities to read, at most 2000 (the default).
  Without `ids` or `content`, more readable entities than the limit
  raise an error, so a large project never gets a partial map by
  accident. Set `limit` yourself to accept the first `limit`
  entities instead. With `ids` or `content`, more ids than `limit`
  is an error.
- `style`: `"title-slug"` (default) or `"id"`. Controls the anchor in
  the default replacement value.
  - `"title-slug"` produces `[Title](#title-slug)` where the slug is
    the title lowercased (Unicode-aware), with non-alphanumeric runs
    collapsed to `-` and trailing `-` trimmed. Matches the
    auto-heading-id rules used by Pandoc, goldmark's
    auto-heading-id extension, and markdown-it-anchor.
  - `"id"` produces `[Title](#tkt-123)` (lowercased ID). For docs
    that emit their own ID-based anchors.
- `format`: `function(entity) → string`. Overrides `style` entirely.
  The callback runs once per entity and must return a string with no
  newlines. The entity table has the usual fields plus a top-level
  `title` convenience.

Unknown option keys raise an error.

Default-form replacement values escape `[`, `]`, and `\` in entity
titles so a malicious or unusual title cannot break out of the
link-text slot. Custom format callbacks remain responsible for their
own escaping.

```lua
-- Common case: link every entity-ID code span to its title-slug anchor.
local refs = rela.md.entity_refs({ content = entity.content })
local ast  = rela.md.parse(entity.content)
ast = rela.md.resolve_refs(ast, refs)
print(rela.md.render(ast))

-- Restrict to tickets and bugs, ID-based anchors:
local refs = rela.md.entity_refs({
  types = {"ticket", "bug"},
  style = "id",
})

-- Fully custom format:
local refs = rela.md.entity_refs({
  format = function(e)
    return "[" .. e.title .. " (" .. e.id .. ")](/x/" .. e.id .. ")"
  end,
})
```

#### `rela.md.resolve_refs(ast, replacements)`

Walks a deep-copied AST and rewrites code-span entity-ID tokens in
block text using the provided map. Returns the new AST; the input is
not modified.

The `replacements` argument is a `{[id] = "<markdown>"}` table:

- Keys are exact code-span content. Values are inline markdown
  fragments to splice in. The fragments are parsed as inline content,
  so `[Title](url)` becomes a structured `link` inline (not opaque
  text) — link URLs survive a subsequent `render` round-trip cleanly.
- Values must not contain `\n` or `\r` (would break paragraph
  structure).
- Hand-built tables can carry any string keys — only the ones whose
  content matches a code span will rewrite.

What the walker visits and what it skips:

| inline kind | behavior |
| --- | --- |
| `code_span` | matched against keys; replaced if a hit |
| `link`, `emphasis`, `strong`, `strikethrough` | recurse into `inlines` |
| `image` | recurse into `alt_inlines` |
| `text`, `raw_html`, `autolink`, breaks | left untouched |
| inside `code_block` or `raw` block | left untouched (parser doesn't emit code-span inlines there) |

#### `rela.md.from_html(html)` and `rela.md.to_html(markdown)`

Convert rich text between HTML and markdown, for sync connectors. Each
returns the converted text and a boolean that is true when something was
dropped. See "Rich text" under [Sync connectors](#sync-connectors) for what
they keep.

## Entity Structure

Entities returned by query functions have this structure:

```lua
{
    id = "TKT-001",
    type = "ticket",
    content = "Markdown body...",
    mod_time = "2024-01-15T10:30:00Z",  -- RFC3339 timestamp
    properties = {
        title = "Fix login bug",
        status = "open",
        priority = "high"
    }
}
```

Entities also have helper methods:

- `entity:prop(name, default)` - Get property with fallback default
- `entity:strip_prefix()` - Get ID without type prefix (e.g., "001" from "TKT-001")
- `entity:is_redacted(name)` - Whether ACL withheld the property (see below)

### Redacted properties

When an ACL policy hides a property from the reading principal, the value is
stripped before the script sees it — `properties.salary` is `nil`. That is
indistinguishable from a property nobody ever filled in, so scripts that render
reports get a blank where "[redacted]" would be more honest.

The `redacted` table names the withheld properties, and `entity:is_redacted(name)`
tests one:

```lua
local p = rela.get_entity("P-1")

if p:is_redacted("salary") then
    rela.output("salary: [redacted]")
else
    rela.output("salary: " .. p:prop("salary", "(not set)"))
end

-- Or iterate everything that was withheld:
for name in pairs(p.redacted) do
    rela.output("withheld: " .. name)
end
```

Two things to know:

- **Names only, never values.** The withheld value is not reachable from
  `redacted`, from `properties`, or via `prop()`. Disclosing the *name* is
  intentional and matches the HTTP API's `_redacted` field: field-level ACL
  hides property values, and the schema that declares property names is
  already served over `/api/v1/_schema`.
- **`false` means "not withheld here", not "you are allowed to see it".**
  Whether field policy is evaluated at all depends on the runtime:

  | Runtime | Entity gating | Field redaction | `is_redacted` |
  |---|---|---|---|
  | Data-entry (documents, views, actions) | yes | yes | meaningful |
  | Scheduler (`run_as:`) | yes | **no** | always `false` |
  | CLI, MCP, docs | no | no | always `false` |

  The scheduler row is the one to watch: scheduled tasks are gated on *which
  entities* they may read, but field-level `visible:` redaction is not applied
  there, so a job sees every property of an entity its identity can read.

## Filter Expressions

The `list_entities` function accepts filter expressions:

```lua
-- Single value
rela.list_entities("ticket", "status=open")

-- Multiple values (OR)
rela.list_entities("ticket", "status=open,in-progress")

-- Not equal
rela.list_entities("ticket", "priority!=low")
```

## Examples

### Generate a Report

```lua
-- Export open tickets as markdown
local tickets = rela.list_entities("ticket", "status=open")

local lines = {"# Open Tickets", ""}
for _, t in ipairs(tickets) do
    table.insert(lines, string.format("- **%s**: %s", t.id, t.properties.title))
end

rela.write_file("open-tickets.md", table.concat(lines, "\n"))
rela.output({exported = #tickets})
```

### Bulk Update

```lua
-- Close all tickets in a completed sprint
local sprint = rela.args[1] or "2024-Q1"
local tickets = rela.list_entities("ticket", "sprint=" .. sprint)

local updated = 0
for _, t in ipairs(tickets) do
    if t.properties.status ~= "done" then
        rela.update_entity(t.id, {status = "cancelled"})
        updated = updated + 1
    end
end

rela.output({sprint = sprint, cancelled = updated})
```

### Find Orphans

```lua
-- Find entities with no relations
local orphans = {}
local types = rela.get_entity_types()

for name, _ in pairs(types) do
    local entities = rela.list_entities(name)
    for _, e in ipairs(entities) do
        local from = rela.trace_from(e.id, 1)
        local to = rela.trace_to(e.id, 1)
        if #from.children == 0 and #to.children == 0 then
            table.insert(orphans, {
                id = e.id,
                type = e.type,
                title = e.properties.title
            })
        end
    end
end

rela.output(orphans)
```

### Create Related Entities

```lua
-- Create test cases from feature acceptance criteria
local feature_id = rela.args[1]
local feature = rela.get_entity(feature_id)

if not feature then
    error("Feature not found: " .. feature_id)
end

local created = {}
for line in feature.content:gmatch("[^\n]+") do
    if line:match("^%s*[-*]") then
        local criterion = line:gsub("^%s*[-*]%s*", "")
        local test = rela.create_entity("test-case", {
            title = "Verify: " .. criterion,
            status = "pending"
        })
        rela.create_relation(test.id, "verifies", feature_id)
        table.insert(created, test.id)
    end
end

rela.output({feature = feature_id, tests_created = created})
```

### Traceability Matrix

```lua
-- Generate requirement-to-test coverage matrix
local reqs = rela.list_entities("requirement")
local matrix = {}

for _, req in ipairs(reqs) do
    local entry = {
        id = req.id,
        title = req.properties.title,
        tests = {},
        covered = false
    }
    
    local trace = rela.trace_from(req.id, 2)
    for _, child in ipairs(trace.children) do
        if child.type == "test-case" then
            table.insert(entry.tests, child.id)
        end
    end
    
    entry.covered = #entry.tests > 0
    table.insert(matrix, entry)
end

-- Summary
local total = #matrix
local covered = 0
for _, entry in ipairs(matrix) do
    if entry.covered then covered = covered + 1 end
end

rela.output({
    matrix = matrix,
    summary = {
        total = total,
        covered = covered,
        uncovered = total - covered,
        coverage_pct = math.floor(covered / total * 100)
    }
})
```

## Security

The Lua runtime is sandboxed for security:

### What a script can read (access control)

When a project has an `acl.yaml`, **read bindings return the acting
identity's view, not the whole graph**. `rela.get_entity`,
`rela.list_entities`, `rela.search`, `rela.get_relations`,
`rela.trace_from`/`trace_to`/`find_path` and `rela.md.entity_refs` all
resolve against whoever the script is running as:

| Where the script runs | Reads as |
|---|---|
| Data-entry action, `export_render`, MCP-invoked | the requesting user |
| Trigger (`flows.yaml`) / cascade | the user whose write fired it |
| Scheduled task | the task's identity (see `run_as` in [Scheduled Tasks](scheduled-tasks.md)) |
| CLI, docs build | unrestricted (operator trust boundary) |

Consequences worth knowing when writing scripts:

- An entity the identity cannot read is simply **absent** — `get_entity`
  returns `nil`, list/search omit it. That is indistinguishable from "does
  not exist", by design.
- `get_relations` is **peer-gated**: a relation appears only when *both*
  endpoints are visible. An empty result means "none you may see", not "no
  such edges".
- Traversals **prune** hidden nodes together with everything beneath them,
  and withhold a path that would run through one.
- `rela.update_entity` reads the *unredacted* entity before writing, so
  updating one property never erases others the caller cannot see.
- Without an `acl.yaml`, everything behaves exactly as it always has.

A script that genuinely needs to read beyond its caller's view has no
implicit escape hatch — that is deliberate. The sanctioned mechanism is the
write-side `rela.bypass_acl` closure, whose read counterpart is tracked
separately.

### Available Libraries

- `string` - String manipulation
- `table` - Table operations
- `math` - Mathematical functions
- `coroutine` - Coroutine support
- `require` - Loads modules from the project's `lib/` directory only (see
  [Sharing code between scripts](#sharing-code-between-scripts))
- Base functions: `print`, `pairs`, `ipairs`, `type`, `tostring`, `tonumber`, `error`, `pcall`,
  `assert`, `select`, `next`, `unpack`

### Unavailable (Security)

- `io` - No direct file system access
- `os` - No system commands
- `debug` - No runtime introspection
- `load`, `loadfile`, `dofile`, `loadstring` - No dynamic code loading
- `package`, `module` - No module search paths; `require` reads only `lib/`.
  A symlink in `lib/` that points outside `lib/` is refused.
- `rawget`, `rawset`, `getmetatable`, `setmetatable` - No metatable manipulation

### AI / Network Access

When `.rela/ai.yaml` is configured, scripts can make HTTP requests to the configured
AI provider via `ai.chat`, `ai.complete`, and `ai.embed`. This means scripts can send
entity content to an external service.

The `http.*` module additionally lets scripts make HTTP(S) requests to
any reachable URL, within the destination address policy described
under [HTTP Functions](#destination-address-policy). Outside tenant mode
localhost and private-network addresses are reachable. **Treat Lua
scripts as trusted code.** Do not run scripts from untrusted sources.

### Resource limits

These limits apply to every script, in every mode:

- A script stops after its timeout (30 seconds by default).
- The call stack holds at most 1024 frames. Deeper recursion fails with
  `stack overflow`.
- The value stack holds at most 65,536 values. A call such as
  `unpack()` on a larger table fails with `registry overflow`, and the
  runtime cannot run another script afterwards.
- `string.rep`, `string.format` and `table.concat` refuse to build a
  string larger than 16 MiB. They fail before they allocate it.
- `string.format` accepts the Lua 5.1 conversions: at most five flags
  from `-+ #0`, a width and a precision of at most two digits each, and
  one of `cdiouxXeEfgGqs`. It raises an error for a longer width or
  precision, an unknown conversion (including the Go verbs `%v` and
  `%t`), a missing argument, and the Go extensions `%[n]` (argument
  index) and `*` (width from an argument). Each conversion uses its own
  argument. It differs from Lua 5.1 in two ways: `%q` quotes with Go's
  rules, and `%x`, `%o` and `%u` print a negative number with a minus
  sign rather than as its two's complement.
- `string.format` checks each argument as Lua 5.1 does. `%d`, `%i`, `%u`,
  `%c`, `%o`, `%x`, `%X`, `%e`, `%E`, `%f`, `%g` and `%G` take a number; a
  string that holds a number also works. `%c` prints one byte. `%s` takes
  any value and prints what `tostring` returns, so a `__tostring`
  metamethod applies. `%q` takes a string or a number. Any other argument
  fails with `bad argument`. So `string.format("%x", "abc")` and
  `string.format("%d", {})` are errors.

There is no limit on the total memory a script uses. The embedded Lua
engine cannot measure it. The `..` operator, `string.gsub` and table
construction are limited only by the timeout. A loop that doubles a
string with `s = s .. s` can use gigabytes of memory in under a second.
Run rela with a memory limit (`GOMEMLIMIT`, a container limit) so a
runaway script cannot exhaust the host. In tenant mode the memory is
shared by every tenant, so one tenant's script can still exhaust it for
all of them. This is a known gap.

API keys are never logged or included in error messages.

### File Writing

Files can only be written to the `output/` directory:

```lua
-- OK: writes to output/report.txt
rela.write_file("report.txt", "content")

-- OK: writes to output/reports/2024/summary.md  
rela.write_file("reports/2024/summary.md", "content")

-- ERROR: path traversal blocked
rela.write_file("../secret.txt", "content")

-- ERROR: absolute paths blocked
rela.write_file("/etc/passwd", "content")
```

## MCP Tools

Lua scripting is available via MCP tools:

| Tool | Description |
|------|-------------|
| `lua_eval` | Execute inline Lua code |
| `lua_run` | Execute a script from `scripts/`, or list them when `path` is omitted |

### lua_eval

Execute inline Lua code:

```text
lua_eval(code: "rela.output(rela.list_entities('ticket'))")
```

### lua_run

Execute a script file with arguments:

```text
lua_run(path: "report.lua", args: ["2024-Q1"])
```

## Validation Rules

Lua can be used in schema validation rules for complex business logic. See the
[Lua Validation](schema.md#lua-validation) section in the Schema Reference for details.

```yaml
validations:
  - name: check-coverage
    description: "Components need 80% test coverage"
    entity_type: component
    lua: |
      local cov = entity.properties.coverage
      if cov == nil then return nil end
      local value = tonumber(cov)
      if value and value < 80 then
        return { message = "Coverage is " .. value .. "%, need 80%" }
      end
      return nil
    severity: error
```

Key differences from script execution:

| Feature | Scripts (lua_eval/lua_run) | Validation Rules |
|---------|---------------------------|------------------|
| Workspace access | Full read/write | Read-only |
| Timeout | None | 5 seconds |
| Output | `rela.output()` | Return `nil` (pass) or `{message=...}` (violation) |
| File I/O | `rela.write_file()` | Not available |
