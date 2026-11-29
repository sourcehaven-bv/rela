---
id: GUIDE-concepts
type: guide
title: "Concepts"
status: published
order: 2
audience: beginner
summary: "Entities, relations, the schema and the graph"
---

rela stores typed data as a graph. You describe the shape of your data in a
schema. rela then checks every write against it and gives you tools to query,
analyze and present the result. This page explains the four ideas everything
else builds on: entities, relations, the schema and the graph.

The examples use a small task tracker with projects, tasks and people. The
same ideas apply to any domain.

## Entities

An entity is one record of a declared type, such as a project, a task or a
person. Each entity has:

- an **id**, such as `TASK-001`;
- a **type**, such as `task`;
- **properties**, the typed fields the schema declares for that type;
- an optional **body** of free markdown text.

```bash
rela create task -P title="Build the landing page" -P status=doing
# ✓ Created task TASK-002
```

rela generates the id from the type's prefix, or you choose it yourself when
the type uses manual ids:

```bash
rela create person --id ada -P name="Ada Lovelace"
```

## Relations

A relation is a typed, directed link from one entity to another. The schema
names each relation type and says which entity types it may connect.

```bash
rela link TASK-002 belongs-to PROJ-001
rela link TASK-002 assigned-to ada
rela link TASK-002 depends-on TASK-001
```

Every relation type can declare an inverse name. The link above reads
`TASK-002 belongs-to PROJ-001` from the task and `PROJ-001 has-task TASK-002`
from the project. You store it once and read it from both ends.

A relation can carry its own properties and body, for example a weight or a
note on why the link exists.

## The schema

The schema is the file `schema.yaml` at the root of a project. It declares:

- the entity types and their properties;
- custom value types, such as an enum of statuses;
- the relation types, which entity types they connect, and how many links
  each entity must or may have;
- validation rules that run on every write.

```yaml
types:
  task_status:
    values: [todo, doing, done]
    default: todo

entities:
  project:
    id_prefix: "PROJ-"
    id_type: sequential
    properties:
      name: { type: string, required: true }
  task:
    id_prefix: "TASK-"
    id_type: sequential
    properties:
      title: { type: string, required: true }
      status: { type: task_status }

relations:
  belongs-to:
    from: [task]
    to: [project]
    inverse: has-task
    min_outgoing: 1
    max_outgoing: 1
```

Every way of writing data goes through the same schema checks: the CLI, the
REST API, the web app, the MCP server, Lua scripts and scheduled tasks. See
the [Schema Reference](schema.md) for every option.

## The graph

Entities and relations together form a graph. Because the links are typed,
you can ask questions that cross them without writing joins.

Find how two entities are connected:

```bash
rela trace path ada PROJ-001
```

```text
ada (person)
  │ assigned-to
  ▼
TASK-002 (task)
  │ belongs-to
  ▼
PROJ-001 (project)
```

Find everything that points at an entity, for example the tasks that depend
on `TASK-001`:

```bash
rela trace to TASK-001
```

```text
TASK-001 Write the copy
TASK-002 Build the landing page [depends-on]
```

`rela trace from` follows the links outward from an entity. The same graph
drives filtered views, roll-up properties computed over related entities,
and exports.

## Storage

By default, each entity is a markdown file with YAML frontmatter, and each
relation is a small file of its own:

```text
entities/
├── projects/PROJ-001.md
├── tasks/TASK-001.md
├── tasks/TASK-002.md
└── persons/ada.md
relations/
├── TASK-002--belongs-to--PROJ-001.md
└── TASK-002--assigned-to--ada.md
```

```markdown
---
id: TASK-002
type: task
title: Build the landing page
status: doing
---

Hero, feature grid and a short getting-started block.
```

These files are easy to read, review in a pull request and version with git.
When you need several users writing at once, run the same project on
[SQLite](sqlite-backend.md) or [PostgreSQL](postgres-backend.md). The
schema, the API and the access rules stay the same.

## Checking the data

The schema says what the data should look like. The `analyze` commands report
where it does not:

```bash
rela analyze cardinality   # entities with too few or too many links
rela analyze properties    # missing or invalid property values
rela analyze validations   # your own validation rules
rela analyze orphans       # entities with no links at all
rela analyze all           # every check, including duplicates and id gaps
```

Run them in CI to keep a shared project consistent.

### Cardinality

`min_outgoing`, `max_outgoing`, `min_incoming` and `max_incoming` on a
relation type say how many links each entity must or may have. In the schema
above, every task must belong to exactly one project. `rela analyze
cardinality` reports a task that belongs to none:

```text
⚠ TASK-003 must have at least 1 'belongs-to' relation(s), has 0
```

The maximums are also enforced on write: rela refuses a new link that would
go over them. See [Cardinality constraints](schema.md#cardinality-constraints)
for the details.

### Orphans, gaps and duplicates

- `rela analyze orphans` lists entities with no relations. They may be
  forgotten, outdated or still in progress.
- `rela analyze gaps` lists missing numbers in a sequence, such as `TASK-003`
  between `TASK-002` and `TASK-004`. It only applies to types with
  `id_type: sequential`.
- `rela analyze duplicates` lists entities with similar titles that may need
  to be merged.

## Audit log

Every write rela performs, through any entry point (CLI, MCP, the web app,
the scheduler, the desktop app), is recorded as an append-only JSONL line
under `.rela/audit/YYYY-MM-DD.jsonl`. The log answers what changed, when, and
on whose behalf:

- **Who changed entity X today?** `jq 'select(.subject.id == "X")' .rela/audit/$(date -u +%Y-%m-%d).jsonl`
- **What did the scheduler do this week?** `cat .rela/audit/*.jsonl | jq 'select(.principal.tool == "scheduler")'`
- **What automation followed my last edit?** Look for records with `triggered_by: "automation:<name>"` near your write.

See [audit-log.md](audit-log.md) for the full record format, the
`Principal{user, tool}` contract, durability caveats, and operator concerns
such as retention and rotation.

## Where to go next

- [Getting Started](getting-started.md) builds the task tracker step by step.
- [Schema Reference](schema.md) lists every schema option.
- [Flows](flows.md) add statuses, transitions and triggers.
- [Data Entry Web App](data-entry.md) puts forms, lists and boards on top of
  the same schema.
- [Best Practices](best-practices.md) covers modelling advice.
