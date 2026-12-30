---
audience: advanced
id: GUIDE-data-migration
order: 25
status: published
summary: Detect schema shape changes and migrate stored content with generated, reviewable migrations
title: Data Migration
type: guide
---

When `schema.yaml` changes shape — a property renamed, a type changed, enum
values remapped — the entities and relations already stored no longer match
the schema. The data-migration system detects this, adopts harmless changes
automatically, and gives you generated, reviewable migration files for the
changes that genuinely require transforming stored content.

This is distinct from `rela migrate` (which upgrades the *syntax* of config
files like `schema.yaml` itself) and from `rela db migrate` (PostgreSQL DDL).
Both of those run before anything described here.

## The shape projection

Two separate questions run this system, and it helps to keep them apart:

- **Which migrations have run?** Answered by NAME, from a list the store
  keeps. That is what decides which files execute.
- **What shape does the stored data conform to?** Answered by the **shape
  projection**, a description of the data-relevant slice of the schema. That
  is what the compatibility gate classifies against and what `rela migrate
  gen` diffs to draft a migration.

The projection has a content hash, used as a cheap "did anything change?"
check. It is not an identity a migration is addressed by.

The projection covers a content hash of the
data-shape-relevant slice of the schema — entity properties (type,
required, list, format, values, default, computed expression), named enum value lists, and
relation types (endpoints, cardinality, symmetry, content flag, scope, relation
properties). Everything else — labels, descriptions, colors, views, forms,
validations, id prefixes — is excluded, so cosmetic edits never
demand a migration.

Each store records both answers — the applied migration names and the
projection its content conforms to — in a **migration record**. Where that
record lives is chosen per backend, because it describes the DATA and so has to
travel with it:

| Backend | Location | Why |
|---|---|---|
| filesystem | `migrations/applied.json`, **committed** | The entities and `migrations/` are tracked by git; a record under the gitignored `.rela/` would be missing from a fresh clone |
| PostgreSQL | `migration_state` in the tenant's schema | Each tenant tracks its own shape, so tenants at different points migrate independently |
| SQLite | `migration_state` in `rela.db` | A shipped single file must carry it, or the receiving copy replays every migration |

`migrations/applied.json` being committed is deliberate, and it is what common
migration tools do with their schema snapshot. It costs a
generated file in git that conflicts when two branches each add a migration —
and that conflict is the point. Git surfaces the collision so a human decides
the order, rather than both branches merging cleanly into an undefined one.

## The compatibility gate

At every process start (server and project CLI commands alike), the gate
compares the recorded projection against the live schema and classifies each
difference:

| Tier | Examples | What happens |
|---|---|---|
| **additive** | new entity/relation type, new optional property, new enum value, loosened cardinality, default changes | adopted silently |
| **drift** | deleted property, deleted entity/relation type, deleted enum value, new *required* or computed property, changed computed expression, relation `scope` change | adopted, with a logged notice per delta |
| **needs-migration** | property type/format change, `list` flip, enum value replacement, endpoint/cardinality narrowing, symmetry flip | **not** adopted — the gate warns and points at `rela migrate gen` |

**Who writes.** The gate always *classifies*; only the `rela migrate`
commands *record* what it classified. A running server never writes the
migration record — on the filesystem backend that record is a git-tracked
file, and a server dirtying an operator's working tree at boot (or needing a
writable project directory on a deploy box) would be wrong. It also means
several server processes starting at once have nothing to race over. The cost
is that a server can serve with an unrecorded *additive* change, which by
definition cannot invalidate stored content; the next `rela migrate` records
it.

A save from the in-app Configure space is the one exception. See
[Migrations from the Configure space](#migrations-from-the-configure-space).

**A store with no record.** With no migrations in the project, the live shape
is adopted as the baseline silently — an existing project joins the system
without ceremony.

With migrations present, **every command refuses to guess**, including
`rela migrate data` itself. Those files may be exactly the ones this store still
needs — or exactly the ones it has already run, with its record lost. Nothing
distinguishes the two from the outside, and both wrong answers lose data:
baselining marks pending migrations applied forever, while running them replays
transforms over already-migrated content.

Resolve it explicitly:

```bash
rela migrate baseline --apply   # the content already matches: record them as applied
```

A fresh clone of a project whose `schema.yaml` moved ahead of its committed
entities is the everyday way to reach this — as is an `applied.json` that was
gitignored by accident.

**Upgrading from the pre-`applied.json` scheme** lands here too. The old record
named migrations `0001-…`, which is not a valid name under the timestamp scheme,
so it cannot be carried across: rename the files in `migrations/`, then
`rela migrate baseline --apply` to record the set. The upgrade refuses rather
than adopting a partial list, because a partially-converted record reads as
"nothing has run" and would replay the whole chain.

While a needs-migration change is pending, writes keep today's behavior
(soft validation warnings); nothing blocks. Run `rela migrate status` to see
where a store stands.

### Deployment preflight

Run `rela migrate status --check-pending -o json` before deployment.
The report gives the shape gate's `status`, the total number of migration
files, the pending filenames in migration order, counts of migration and
drift changes, and a `ready` flag. It omits row samples and step values.

A data-only migration can leave the shape `in-sync` while `ready` is false.
The default exit status still checks only the shape gate. With
`--check-pending`, any unapplied file also causes exit 1. On an
unbaselined store the report lists all files because there is no applied
record. Resolve the baseline before assuming those files need to run.

Use `rela migrate data` to preview execution. The status check compares
names and shape compatibility without running steps or predicting their
success.

### The rename blind spot

A diff cannot distinguish *rename `status` → `state`* from *delete `status`,
add `state`*. Both classify as drift and auto-adopt, but the gate flags the
pair loudly: if it **was** a rename, generate and run a migration before the
orphaned values are garbage-collected. The GC grace period (below) is the
safety net — a missed rename costs eventual, recoverable loss, never
immediate loss.

## Migration files

Migrations are YAML files you commit under `migrations/`, named with a
**timestamp prefix** (`20260919143022-rename-status.yaml`). Names sort
lexicographically, which for a timestamp is chronologically, so the file order
is the run order.

A timestamp rather than a sequence number because sequence numbers collide
silently across concurrent branches: two pull requests cut from the same commit
both pick the same next index, and since nothing else about the filenames
differs, git merges both cleanly into an undefined order.

Each file embeds the schema shape before and after it, so it is self-contained:

```yaml
description: status rework
steps:
  - rename_property: {entity: task, from: status, to: state}
  - map_values:
      entity: task
      property: state
      mapping: {open: todo, wip: doing}
  - convert: {entity: task, property: due, to_type: date, from_format: "01/02/2006"}
from_projection: { ... }   # the shape before this migration
to_projection: { ... }     # the shape after it
```

The projections are not decoration. Step targets are validated against the
shapes **this file** spans — `rename_property{from: status, to: state}` is
well-formed only where `status` exists in the from-shape — and by the time a
later migration has run, the live schema no longer contains it. They are also
what lets a file be refused when it spans a change its steps do not answer (see
`migrate_face` below).

### Data-only migrations

A migration does not have to change the schema. A backfill, a de-duplication,
or a correction of values an old bug wrote is an ordinary migration file whose
two projections are the same:

```yaml
description: backfill owner on tasks that have none
steps:
  - set_default: {entity: task, property: owner, value: unassigned}
from_projection: { ... }   # identical to to_projection
to_projection: { ... }
```

It runs because its name is not in the applied list. `rela migrate gen` will
not draft one — there is no schema diff to draft from — so write it by hand.

### Steps

Every step is **idempotent**: re-running a migration after a crash is the
recovery mechanism, so a step that finds nothing left to do does nothing.

| Step | Effect |
|---|---|
| `rename_property: {entity, from, to}` | moves the value to the new key (only where the old key exists) |
| `rename_entity_type: {from, to, where?, ids?}` | rewrites `type:` on every entity of the old type (IDs are unchanged); with `where` or `ids` only on a subset, see [Splitting a type](#splitting-a-type) |
| `rename_relation_type: {from, to}` | recreates each relation under the new type, then deletes the old (relation history starts a new lifetime); refused when the two types differ in `scope` |
| `reverse_relation: {type}` | swaps `from` and `to` on every stored edge of a relation type, after you swap the endpoints in `schema.yaml` |
| `rename_face: {entity, from, to}` | moves every row stored at one content state to another (IDs are unchanged) |
| `migrate_face: {entity, property, mapping}` | moves existing rows onto the face they belong to when a type gains its first faces; **required** in any file spanning that change |
| `map_values: {entity, property, mapping}` | remaps enum values (scalar and list properties); unmapped values are left and reported |
| `set_default: {entity, property, value, only_missing}` | backfills a value (`only_missing` defaults to true) |
| `recompute_computed: {entity}` | recomputes all materialized computed properties for an entity type in dependency order |
| `assign_sequence: {entity, property, date_property?}` | gives a number to every entity without one, for a new [sequence property](schema.md#sequence-properties). The order is that of `date_property`, then the id, and the date also decides the period. `date_property` is required when the format has a date. Entities without a readable date get no number and are reported |
| `convert: {entity, property, to_type, from_format?, to_format?}` | coerces values to `string`/`integer`/`decimal`/`boolean`/`date`/`datetime`, restructuring scalar↔list to match the schema; unconvertible values are **left in place** and reported |
| `canonicalize_dates: {entity?}` | rewrites every value of a `date` property in the default `YYYY-MM-DD` format as that form, taking the UTC day of a timestamp (`2026-12-04T23:00:00-05:00` becomes `2026-12-05`); without `entity` it covers every type. Values it cannot read, such as `TBD`, are **left in place** and reported. Run it once on data written before rela stored dates in this form, so filters compare those values too |
| `drop_property: {entity, property}` | deletes orphaned values (only for properties the new schema no longer declares) |
| `drop_entities: {type}` / `drop_relations: {type}` | deletes records of a type the new schema no longer declares |
| `lua: {entity, script}` | the escape hatch — see below |

Step targets are validated against the embedded projections when the file is
parsed: a typo'd entity type or property is an error, never a silent no-op.
Migration names are validated too — a name must be
`<14-digit timestamp>-<lowercase-slug>.yaml` — because the applied list records
names and compares them against directory entries, and a case-folding
filesystem would otherwise make one file look like two entries.
Deletes are first-class steps — putting one in a reviewed migration file *is*
the operator consent — but the generator only ever emits them commented out.
Adding or changing a computed property emits one active
`recompute_computed` step per affected entity type. The step refreshes the
whole graph, so dependent computed properties cannot retain stale values.
Adding a sequence property emits an `assign_sequence` step with a guessed
`date_property`. If the property may replace an older one, the rename comes
first, so existing numbers are kept. Renaming a sequence property or its entity type also moves the
last number given out.

### Splitting a type

A `rename_entity_type` step with `where:` or `ids:` renames only some
entities of a type. Use it to split one type over several, for example when
a type becomes an abstract type with variants. Every entity keeps its id, so
relations, comments and version history stay attached.

```yaml
steps:
  - rename_entity_type:
      from: taak
      to: projecten.taak
      where: {soort: [ontwikkeling, onderhoud]}
  - rename_entity_type: {from: taak, to: isms.taak}   # the rest
```

- `where:` maps a property to one value or a list of values. An entity is
  selected when every listed property holds one of its values. An entity
  without the property is not selected. The property must be a scalar
  `string`, enum, `boolean` or `integer` property of the old type in the
  from-schema, and an enum value must be one the schema declares. This is the
  mapping form of a roll-up `where:`, not the list of filter strings that
  validations and schedules use.
- `ids:` lists the entities to rename. Use it for entities that no property
  value tells apart, or that hold a value the schema does not declare. An id
  that is not of the old type is reported in the step's notes.
- One step takes `where:` or `ids:`, not both. Write a separate step for each.

A split is checked as a whole when the file is parsed:

- A filtered rename after an unfiltered rename of the same type is refused,
  because the unfiltered step already moved every entity.
- When the to-schema no longer declares the old type, the file must end the
  split with an unfiltered `rename_entity_type` of that type. Without it the
  rest would become orphaned data, which garbage collection deletes after the
  grace period. A `drop_entities` step does not count.

When it runs, each step of a split:

- decides per entity, not per content state. When the content states of one
  entity disagree on the `where:` properties, the step fails and names them;
  move those entities with an earlier `ids:` step.
- checks the relations of every entity it moves. When the to-schema does not
  allow the new type at that end of a relation, the step fails before it
  writes anything and lists the relations. This applies to the unfiltered
  rest of a split as well. A `rename_relation_type` must therefore come
  before the split; a file that puts one after it is refused.
- lists every id it selected in its notes. A step with `ids:` or `where:`
  that matches nothing notes that; the unfiltered rest adds no note. Matching
  nothing is not an error: a re-run finds nothing left to move.
- in a dry run, leaves out the ids an earlier step of the split selected, so
  every count is what the step would do on apply.

Two things to keep in mind when you write the file. Put the split before
any step that may change a property its `where:` names: `rename_property`
(from or to it), `map_values`, `set_default`, `drop_property`, `convert`, a
`lua` or `recompute_computed` step on the type, or an unfiltered
`rename_entity_type` into it. The file is refused otherwise, because apply would select other rows than the
dry run. And a later step that names the old type,
such as `map_values` or `set_default`, sees only the entities the split left
there.

A split renames no type as a whole, so the
[classification overlay](classification.md) does not follow it: entries keyed
by the old type are reported as stale, and you assign them to the new types
by hand. To undo a split, write a migration with an unfiltered
`rename_entity_type` from each new type back to one type.

### Renaming a content state

`rename_face` moves rows between coordinates. A face is not part of the entity
id — it is a separate field — so no id is rewritten and relations keep their
endpoints, exactly as with `rename_entity_type`.

A face's declared name is its stored coordinate, so a rename is always a
named-to-named move and there are no special cases. A rename whose source and
destination are the same name is a no-op and the step does nothing.

A rename onto an occupied coordinate is refused: the entity has content at
both, so this is a *merge* rather than a rename, and moving would destroy one
side. Decide which content wins and express it as a drop plus a rename.

### Adding or removing faces on a type that holds data

Gaining or losing `faces:` needs a migration, and the classifier says so:
`faces_introduced` and `faces_removed` are both needs-migration findings rather
than drift.

The reason is that a type declaring no faces keeps its single state at the
**zero coordinate**, while a type declaring `faces:` keeps every state under a
face name and nothing at the zero coordinate. Adding faces to a populated type
therefore leaves every existing row at a coordinate that names no declared
face. Nothing looks broken — no row moved and no value changed — which is
exactly why the store will not adopt the shape on its own: only you can say
which face the existing content became.

`rename_face` cannot express this move: it requires a declared face name on
both sides, and the zero coordinate is not one. `migrate_face` is the step that
can, and the next section covers it — a file spanning this change without one
is refused, so a populated type is migrated in the ordinary way rather than
exported and reimported.

Removing faces is the mirror: rows sitting at named faces belong to no declared
face afterwards, and the type's single state is a coordinate none of them
occupies.

Two consequences are worth checking at the same time:

- **Write grants in `acl.yaml` must name the face.** A bare `update: [policy]`
  addresses the zero coordinate, so once `policy` declares faces it is a load
  error, which names the grant. Rewrite it to name each face:
  `update: [policy@draft]`. A faced user or group type is refused the same
  way.
- **Creates must name a face.** A `POST` that omits one is refused with
  `face_required` once the type is faced. See the
  [Content States guide](content-states.md) for the request shape.

### Adopting content states on data you already have

Giving a type its first faces needs a migration, and the reason is that nothing
visible happens. A type with no faces stores its single state at the zero
coordinate, which names no face; declaring faces leaves every existing row
sitting there. No row moves, no value changes, and the rows now belong to no
declared face — which is why the store will not adopt the shape on its own.

`migrate_face` moves them:

```yaml
- migrate_face:
    entity: article
    property: status
    mapping:
      draft:     draft
      active:    published
      withdrawn: published
```

Each value of the keying property names the face its rows move to. The move is
real: the row is created at the new coordinate and the zero-coordinate row is
removed.

The row's relations follow their scope. A `scope: content` edge belongs to the
row, so it moves to the new face with it. An identity-scoped edge belongs to the
entity, so it stays where it is. `rename_face` and `rela migrate adopt-face`
move edges the same way, and `rename_face` also returns an identity-scoped edge
it finds on the old face to the entity. If a move fails part-way, run it again:
each row's source is removed last, so a second run finishes the edges the first
did not. On the file backend, rows moved before the failure stay moved.

A migration file written before relation scopes were recorded cannot tell the
two kinds apart. Such a file refuses to move a row that has relations; generate
it again with `rela migrate gen`.

**The mapping must cover every value of the property.** That is the safety
property, not a formality — a value you leave out keeps its rows at the zero
coordinate, where they name no face, and once the keying property is dropped
(often in the same migration) nothing records what they were. Requiring every
value to name a face turns "I did not think about `withdrawn`" into a parse
error instead of a silent loss.

Two more rules:

- **Put it before any `drop_property` of the property it reads.** The wrong
  order is refused at parse time, since the step would have no values to key on.
- **Rows whose value is unset, or outside the declared set, stay where they
  are** and are reported. They are not given a guessed face.

**A file that spans this schema change and does not migrate the rows is
rejected.** That is the point of the step: before it existed, such a file
parsed, applied, advanced the marker and reported the schema in sync while every
row was left stranded. `rela migrate gen` therefore drafts a real `migrate_face`
step with every value pre-listed against `CHANGEME`, and `CHANGEME` is not a
face — so an unedited draft will not apply either. You have to say where the
rows go.

Faced → flat (`faces_removed`) is the mirror case and is not covered: rows at
named faces would have to move back, and deciding which one wins when several
hold content is a merge rather than a move.

### Repairing rows that are already stranded

`migrate_face` runs across the moment a type gains faces. Rows can also be
found at the zero coordinate on a type that has declared faces for a while —
data written before the faces existed, a hand-edited file, an import, a seed.
`rela analyze states` reports them as `bare-row-on-faced-type`.

There is no schema change to hang a migration on here: the schema is already
correct and the data is behind it. `rela migrate adopt-face` moves them,
keyed the same way and dry-run by default:

```bash
rela migrate adopt-face --entity article --property status \
    --map draft=draft --map active=published --map withdrawn=published
rela migrate adopt-face --entity article --property status \
    --map draft=draft --map active=published --apply
```

The mapping does **not** have to be exhaustive, and that is the one deliberate
difference from `migrate_face`. That step runs in the same file as the
`drop_property` that erases the values it keys on, so a value left out becomes
unrecoverable. Nothing is dropped here: a value you leave out keeps its rows
where they are, still reported by `analyze`, still fixable by re-running with a
wider mapping. Rows whose value is unset or outside the mapping are reported
rather than given a guessed face. The report counts them and leaves their
values out; add `--show-values` to list the values.

A destination that already holds different content is refused, naming the id —
the entity has two distinct states, so this is a merge to decide rather than a
move to perform.

### Reversing a relation

Deciding that `blocks` should point from feature to ticket rather than ticket to
feature is two changes: swap `from:` and `to:` in `schema.yaml`, and rewrite the
stored edges to match. The schema edit is yours; `reverse_relation` does the
data.

```yaml
steps:
  - reverse_relation: {type: blocks}
```

The classifier recognises the swap as one `relation_endpoints_swapped` finding
rather than two unrelated endpoint narrowings, so `rela migrate gen` drafts the
step for you, and a file spanning the change without it is refused.

**Swap the cardinality bounds too.** `min_outgoing`/`max_outgoing` and
`min_incoming`/`max_incoming` describe the two ends, so reversing the endpoints
without exchanging the bounds leaves the migrated data violating the schema it
was migrated to satisfy. The generator warns when it spots this.

Three kinds of relation type are refused rather than reversed:

- **`scope: content`** (and any type with a state-tailed edge in the store). An
  edge attaches to a specific content state on its TAIL, and a head has no face
  slot at all — there is deliberately no `ToFace`, which is what makes
  cross-world dangling references inexpressible. A reversed state-tailed edge
  has nowhere to put the face, and since the tail is part of the edge's
  identity, two edges differing only by it would merge into one. Checked against
  the stored data, not the declaration.
- **Overlapping endpoints**, where an entity type appears on both sides. An edge
  between two entities of the shared type satisfies both directions, so nothing
  can tell a reversed edge from one still to be reversed. (This covers
  self-referential types such as `task --blocks--> task`.)
- **`symmetric: true`**, where direction carries no meaning and the rewrite
  would churn every edge to no effect.

A type holding a pair that points both ways (`A → B` and `B → A`) is refused at
the point of use, on the dry-run as well as the apply: swapping them would land
both on the same triple and merge two distinct edges. Nothing is written.

**Version history survives on the database backends.** The rewrite is pushed
into the store, so PostgreSQL and SQLite re-key the rows in place and each edge
keeps its lineage — history before and after the reversal reads as one
continuous lifetime. The filesystem backend encodes the endpoints in the
relation's FILENAME, so there it is a genuine move (and there is no version
history to preserve).

### Changing a relation's scope

A relation's `scope` decides which tail its stored edges hang from. A
`scope: content` edge hangs from one face of its source; an identity-scoped
edge hangs from the entity. Changing the scope does not move any stored edge:
each keeps the tail it was filed under. The gate reports the change as drift,
because the edges stay readable, but they are not where the new scope expects
them. After a change to identity scope, an edge that still hangs from a face
can be deleted but not updated, because identity-scoped writes refuse a face
tail.

A project whose recorded shape predates scopes in the projection gets no scope
delta on its first start after the upgrade. The recorded shape cannot say what
the scope was, so the gate adopts the new shape without a notice.

`rename_relation_type` copies each edge's tail as it is, so it refuses to
rename between a content-scoped and an identity-scoped type. Rename between
types of the same scope, and change the scope as a separate schema edit. No
declarative step rewrites relation tails yet.

### The Lua escape hatch

For transforms no declarative step covers (splitting one property into two,
cross-record derivations), a `lua:` step runs an operator-authored **pure transform**:

```lua
-- migrations/0002-split-name.lua
function migrate(entity)
  -- entity = { id, type, face, content, properties = {...} }
  local name = entity.properties.name
  if name == nil then return nil end          -- nil = leave unchanged
  local first, last = string.match(name, "^(%S+)%s+(.*)$")
  return {
    properties = { first_name = first, last_name = last },
    unset = { "name" },                        -- properties to remove
    -- content = "...",                        -- optionally replace the body
  }
end
```

The script never writes anything itself — the migration runner applies the
returned patch with raw store access. That is deliberate: migration input is
by definition invalid under the new schema, so the normal write path
(validation, triggers, state machines) must not run. The sandbox has no
`io`, `os`, or file access, and no `require`: a migration must transform the
same way when it is re-run later, and a shared module in `lib/` may have
changed since. Use `entity: "*"` (quoted) to transform every
entity, including entities whose type the new schema no longer knows.
Scripts must be idempotent, like every other step.

#### Reading the graph

A script can read other entities and relations, for example to classify an
entity by what it is linked to. Three functions are available:

| Function | Returns |
|----------|---------|
| `rela.get_entity(id)` | the entity as a table, or `nil` if there is none |
| `rela.get_faces(id)` | every stored face of the entity, as an array of tables (empty if there is none) |
| `rela.get_relations({from=, to=, type=})` | an array of relations |

`rela.get_entity` and `rela.get_relations` take the same arguments as in
[Lua scripting](lua-scripting.md), but check them more strictly (see below).
This example sets `soort` on every task. A task with a `gaat_over` relation to
an `ncr` entity becomes `corrective_action`; every other task becomes
`general`:

```lua
-- migrations/20261013120000-taak-soort.lua
function migrate(taak)
  local soort = "general"
  for _, r in ipairs(rela.get_relations({ from = taak.id, type = "gaat_over" })) do
    local target = rela.get_entity(r.to)
    if target ~= nil and target.type == "ncr" then
      soort = "corrective_action"
    end
  end
  if taak.properties.soort == soort then return nil end  -- already done
  return { properties = { soort = soort } }
end
```

An entity table has `id`, `type`, `face`, `content` and `properties`. The
entity passed to `migrate()` has the same fields. A relation table has
`from`, `type`, `to`, `from_face`, `content` and `properties`.

These rules apply to the reads:

- **No writes.** `rela` holds only these three functions. The script still
  changes the graph only through the patch it returns.
- **A step does not see its own patches.** The runner calls `migrate()` for
  every entity before it writes any patch. So the result for one entity never
  depends on whether another entity was already patched in the same step.
  This also holds for the entity being migrated: `rela.get_entity(e.id)`
  returns the stored row, not the table passed to `migrate()`. A later step
  reads the results of earlier steps.
- **A dry run writes nothing.** In `rela migrate data` without `--apply`,
  every step therefore reads the store as it was before the run, including
  steps that come after a step that would change it. The dry-run counts of
  such a step can differ from what `--apply` does.
- **Other writers are not locked out.** The migration lock stops other
  migration and garbage-collection runs, not ordinary edits. Run a migration
  that reads the graph while nobody else is editing.
- **Reads see raw data.** They ignore access rules and validation, and they
  return entities whose type the new schema no longer knows.
- **Faces.** `rela.get_relations` returns the edges of every face; compare
  `r.from_face` with `e.face` to keep only the edges of the row being
  migrated. `rela.get_entity("ID@face")` reads one face. A bare id returns the
  only stored row of that entity; if the entity has more than one face, the
  call raises an error that lists them. Relations point at bare ids, so use
  `rela.get_faces(r.to)` when the target type has faces.
- **Mistakes raise.** A filter value that is not a string or is empty, an
  unknown option name, an empty options table, and an argument that is not a
  table all stop the step with an error. They are never treated as "no
  filter". An empty table is what `{ from = e.properties.owner }` becomes when
  `owner` is missing. To read every relation, call `rela.get_relations()`
  without an argument.

To keep a step idempotent, base its decisions on data the step does not
change itself, such as relations or other entity types. If a run stops
halfway, the re-run sees the patches that were already written, so a step
that reads what it writes can decide differently the second time.

Each call reads the store. On PostgreSQL and SQLite a filtered call uses an
index. On the filesystem backend each call scans the in-memory index of all
entities or relations, so a step that reads for every entity takes time in
proportion to entities times relations. That is fine for a few thousand
entities.

## Workflow

```text
edit schema.yaml              # the incompatible change
rela migrate gen              # drafts migrations/<timestamp>-<slug>.yaml
$EDITOR migrations/2026*      # review: confirm GUESSes, fill TODOs
rela migrate data             # dry-run: per-step counts + validation delta
rela migrate data --apply     # execute
git add schema.yaml migrations/ && git commit
```

Commit `migrations/applied.json` along with the migration: on the filesystem
backend it is how a clone knows what has already run.

The output of `rela migrate data` names entities, properties and relations,
but not stored values. A note such as "cannot convert a stored value" or a
`lua:` script error leaves the value out, because the output can end up in a
deploy log and a value can be personal data. A script error keeps only the
line it came from, and `print()` in a script prints nothing. A `migrate_face`
step counts the rows with a value outside its mapping without listing the
values. To see the values while you debug locally, add `--show-values`.

`gen` diffs the recorded projection against the live schema and emits
best guesses: same-shaped remove+add pairs become `rename_property` /
`rename_entity_type` steps marked `# GUESS`, enum replacements become
`map_values` stubs marked `# TODO`, type changes become `convert` steps, and
deletions appear only as commented-out cleanups. **The review is the safety
mechanism** — never apply a draft unread.

Applies are serialized by a **migration lock**: `rela migrate data --apply`,
`rela migrate gc --apply`/`--scan`, and the server's GC sweep all take a
per-store lock before writing, so two concurrent runs cannot interleave — the
second fails fast with "another migration or GC run is active" (the sweep
just skips its cycle, and the startup gate skips persisting an adoption
until the holder finishes). On PostgreSQL the lock is a schema-scoped
advisory lock, so tenants sharing a database never block each other; on the
filesystem backend it is a lock file under `.rela/` (single machine, with
stale-lock detection after a crash). Dry-runs never take the lock.

One caveat on crash recovery: staleness is judged by whether the recorded
process id is still alive on this machine, never by age (a long migration
is not a crash). If a crashed run's pid has been recycled by an unrelated
process, the lock stays honored — the remedy is simply removing
`.rela/migration.lock` by hand once you have confirmed no migration is
running.

`data` runs every migration whose name is not in the applied list, in file-name
order. A store that is several versions behind catches up in one run, and a
tenant with its own applied list catches up independently of its siblings. The
record advances after each file completes — a crash mid-run is recovered by
re-running.

**The applied list is the only thing preventing a double-apply**, which makes
step idempotency load-bearing rather than merely advisable. Every step must be
safe to re-run: re-running after a crash is the documented recovery path, and a
record restored from a backup will replay whatever it has forgotten. The
declarative steps are idempotent by construction; a `lua:` step is idempotent
only if you wrote it that way.

Execution writes raw batches to the store (bypassing per-entity validation,
triggers, and ACL — the trust boundary is your shell, exactly like
`rela db migrate`). Each applied file emits one audit record with names and
counts, never content. On PostgreSQL, migrated content appears in
the version history attributed to the operator with the `data-migration`
tool, and destructive steps capture pre-delete snapshots synchronously.

## Reviewing a change before you commit it

`rela migrate diff` compares `schema.yaml` (with its includes) as committed at
a git ref with the working tree, and lists every added, removed and changed
entity type, property, relation type and named enum, grouped by tier:

```bash
rela migrate diff                         # against HEAD
rela migrate diff --ref develop           # against a branch, tag or commit
rela migrate diff --ref develop --write   # also draft the migration
rela migrate diff --stdout                # print the draft instead
rela -o json migrate diff                 # machine-readable list
```

It reads the old schema from git, not from the store, so it works before
anything has been recorded and on a branch that has not run its migrations.
`--write` drafts the same file as `gen`, with the ref's shape as
`from_projection`; it does nothing for a purely additive change. A ref without
a schema file counts as an empty schema. The schema at the ref is not
validated like the live one, so `diff` refuses it when a type, property,
relation, face or enum name holds a control character such as a line break.

`gen` and `diff` differ in what they compare against. `gen` starts from the
shape the store has recorded, which is what `rela migrate data` resolves
against. `diff` starts from a commit. When the two differ, `diff` says so;
prefer `gen` when you want the migration for this store.

## Migrations from the Configure space

With `rela-server --config-editing`, an operator can change `schema.yaml` from
the web app. See [the Configure space](data-entry.md#configure-space). When a
change does not fit the stored records, the save generates the migration
itself:

| Change in the app | Generated step |
|---|---|
| Rename a property | `rename_property` |
| Remove or rename a choice option that records use | `map_values`, to the target the user chose |
| Some changes to a property's type | `convert` |

The save writes `migrations/<timestamp>-<slug>.yaml`, runs it, records it in
`migrations/applied.json`, and writes a `data-migration` audit record. This is
the same as `rela migrate data --apply`. The file is an ordinary migration
file: commit it with the changed `schema.yaml` and `applied.json`.

**The save also writes the migration record.** Before it writes a migration
file, it records the current shape when that shape changed compatibly. This is
the same adoption `rela migrate` performs. It amends the rule in
[The compatibility gate](#the-compatibility-gate) that only the CLI writes the
record. A Configure save is the only server-side writer.
Starting a server still writes nothing.

A save is refused while the record is not ready:

- stored records do not match the current schema;
- a migration file has not run yet;
- the store has no record and the project has migrations.

Run `rela migrate status` and `rela migrate data` (or `rela migrate baseline`)
on the server first.

Some changes need a step the app cannot generate: relation changes, face
changes, and changes to choice values a relation uses. The save refuses them.
Use `rela migrate gen` and write the migration by hand.

A save takes the same migration lock as `rela migrate data --apply`. While
another migration or GC run holds it, the save is refused and nothing is
written. If the migration fails after it started, the new configuration keeps
serving and the save reports the migration as incomplete. Retrying runs the
rest. This relies on every step being safe to re-run, as described in
[Workflow](#workflow).

## Garbage collection

Deleted-from-the-schema data is **not** deleted from the store. It sits
orphaned (invisible to validation, preserved by partial writes) and is
recorded in a drift ledger with a first-seen timestamp. A periodic GC sweep
removes it only after a **grace period** (default 30 days):

- The sweep never runs while the gate reports needs-migration — a pending
  migration may be about to transform exactly that data.
- If the schema re-declares a property or type before the deadline, the
  ledger entry is dropped and the data survives.
- Deletions are audited (`data-gc` records) and, on PostgreSQL, captured
  into version history first.

Controls: `RELA_DATA_GC=off` disables the sweep; `RELA_DATA_GC_INTERVAL`
(default `1h`) and `RELA_DATA_GC_GRACE` (default `720h`) tune it. Run it
manually with `rela migrate gc` (dry-run) / `rela migrate gc --apply`;
`--scan` additionally sweeps the store for legacy orphans that predate the
ledger. To delete orphaned data *immediately*, put an explicit `drop_*` step
in a migration instead.

## Two hashes, on purpose

PostgreSQL version history content-addresses a *render* projection of the
schema (how a historical version displays), while migration uses the *shape*
projection (whether stored data fits). They churn on different edits by
design — a new display label changes neither; a relation-property change
moves only the shape hash. Don't try to unify them.
