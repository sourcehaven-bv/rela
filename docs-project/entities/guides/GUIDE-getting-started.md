---
id: GUIDE-getting-started
type: guide
title: "Getting Started"
status: published
order: 1
audience: beginner
summary: "Install rela, define a schema and build a small task tracker"
---

This guide installs rela and builds a small task tracker with projects,
tasks and people. It takes about ten minutes. Read [Concepts](concepts.md)
for the ideas behind each step.

## Installation

### Using Go

```bash
go install github.com/Sourcehaven-BV/rela/cmd/rela@latest
go install github.com/Sourcehaven-BV/rela/cmd/rela-server@latest
```

`rela` is the command-line tool. `rela-server` serves the REST API. It has no
web UI. The web app and the desktop app are built from the separate
[rela-deck](https://github.com/sourcehaven-bv/rela-deck) repository. Its
`rela-deck` binary serves the API and the web app.

### Building from Source

```bash
git clone https://github.com/Sourcehaven-BV/rela.git
cd rela
go build -o rela ./cmd/rela
go build -o rela-server ./cmd/rela-server

# Optionally install to your PATH
mv rela rela-server /usr/local/bin/
```

## Create a project

```bash
mkdir tracker
cd tracker
rela init
```

This creates:

- `schema.yaml`, which defines your entity types and relations;
- `entities/`, where entity files are stored;
- `relations/`, where relation files are stored;
- `.rela/`, a local cache and the audit log, added to `.gitignore`.

`rela init` writes a starter schema for software architecture, with
requirements, decisions, solutions and components. You will replace it with
your own in the next step.

## Define your schema

Replace the contents of `schema.yaml` with:

```yaml
version: "1.0"

types:
  task_status:
    values: [todo, doing, done]
    default: todo

entities:
  project:
    label: Project
    id_prefix: "PROJ-"
    id_type: sequential
    properties:
      name:
        type: string
        required: true

  task:
    label: Task
    id_prefix: "TASK-"
    id_type: sequential
    properties:
      title:
        type: string
        required: true
      status:
        type: task_status

  person:
    label: Person
    id_type: manual
    properties:
      name:
        type: string
        required: true

relations:
  belongs-to:
    label: belongs to
    from: [task]
    to: [project]
    inverse: has-task
    min_outgoing: 1
    max_outgoing: 1

  assigned-to:
    label: assigned to
    from: [task]
    to: [person]
    inverse: works-on

  depends-on:
    label: depends on
    from: [task]
    to: [task]
    inverse: blocks
```

This declares three entity types, a status enum and three relation types.
Every task must belong to exactly one project. See the
[Schema Reference](schema.md) for every option.

## Add data

Create a project, two tasks and a person:

```bash
rela create project -P name="Website relaunch"
# ✓ Created project PROJ-001

rela create task -P title="Write the copy"
# ✓ Created task TASK-001

rela create task -P title="Build the landing page" -P status=doing
# ✓ Created task TASK-002

rela create person --id ada -P name="Ada Lovelace"
# ✓ Created person ada
```

Link them:

```bash
rela link TASK-001 belongs-to PROJ-001
rela link TASK-002 belongs-to PROJ-001
rela link TASK-002 depends-on TASK-001
rela link TASK-002 assigned-to ada
```

## Look at your data

List everything, or one type:

```bash
rela list
rela list tasks
```

```text
 ID        TYPE  TITLE                   STATUS
 TASK-001  task  Write the copy          todo
 TASK-002  task  Build the landing page  doing
```

Show one entity with its relations:

```bash
rela show TASK-002
```

```text
TASK-002 (task)
────────────────────────────────────────────────────────────
Title:  Build the landing page
Status: doing

Relations:
  → TASK-002 assigned-to ada
  → TASK-002 belongs-to PROJ-001
  → TASK-002 depends-on TASK-001
```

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

## Check your data

Create a task without a project, then run the checks:

```bash
rela create task -P title="Plan the launch"
rela analyze cardinality
```

```text
⚠ TASK-003 must have at least 1 'belongs-to' relation(s), has 0
```

Link it to fix the warning:

```bash
rela link TASK-003 belongs-to PROJ-001
```

`rela analyze all` runs every check, including orphans, duplicates and
missing ids. Run it in CI to keep a shared project consistent.

## Look at the files

Everything you created is plain text:

```text
schema.yaml
entities/
├── persons/ada.md
├── projects/PROJ-001.md
└── tasks/TASK-001.md …
relations/
├── TASK-001--belongs-to--PROJ-001.md
└── TASK-002--assigned-to--ada.md …
```

Commit the project to git to get history and review for free.

## Serve the API and the web app

This step uses `rela-deck` from the rela-deck repository. It reads
`data-entry.yaml` for the web app's lists, forms and menu. Without it,
`rela-server -project .` serves the same API with no web app.
The smallest one gives the app a name:

```bash
cat > data-entry.yaml <<'EOF'
version: "1.0"
app:
  name: "Tracker"
EOF
rela-deck -project .
```

The server listens on <http://localhost:8080>. Open it for the web app, or call
the API:

```bash
curl localhost:8080/api/v1/tasks/TASK-001
```

By default there is no sign-in: the server trusts anyone on this machine. Put
it behind an identity provider before you expose it to a network. See
[Server Security](server-security.md).

## Next steps

- Put a web app on the same data: forms, lists and boards configured in
  `data-entry.yaml`. See [Data Entry Web App](data-entry.md).
- Add statuses, transitions and triggers with [Flows](flows.md).
- Let AI agents work with your data through the [MCP Server](mcp-server.md).
- Automate with [Lua Scripting](lua-scripting.md) and
  [Scheduled Tasks](scheduled-tasks.md).
- Look up every command in the [CLI Reference](cli-reference.md).

### Tutorials

- [Hybrid Project Management](tutorials/project-management-tutorial.md)
  builds a fuller project tracker.
- [Cataloguing a Vinyl Record Collection](tutorials/record-collection-tutorial.md)
  models artists, releases and the copies on your shelf.

## Shell completion

Enable tab completion for your shell:

```bash
# Bash
rela completion bash > /etc/bash_completion.d/rela

# Zsh
rela completion zsh > "${fpath[1]}/_rela"

# Fish
rela completion fish > ~/.config/fish/completions/rela.fish

# PowerShell
rela completion powershell > rela.ps1
```

## Common workflows

### Bulk import

Import many entities at once from JSON, YAML or CSV:

```bash
rela import entities.json
rela import data.yaml
rela import entities.csv

# Check before importing
rela import --dry-run data.json
```

See the [Export Guide](export.md#importing-data) for the import formats.

### Graph export

Export the graph for Graphviz:

```bash
# Generate a DOT file
rela graph --file tracker.dot

# Render to PNG (requires Graphviz)
rela graph --file tracker.png -f png
```

### Tracing

See what an entity links to, and what links to it:

```bash
rela trace from PROJ-001
rela trace to TASK-001
```
