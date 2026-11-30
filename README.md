<!-- This file is auto-generated from docs-project/entities/. Do not edit directly. -->

# Rela

A schema-driven backend for typed data. Write one YAML schema and get typed entities and
relations, a REST API, a web app, a CLI and an MCP server. Access control, validation,
workflows and history are built in. Data starts as plain markdown files in git, and the
same project runs on SQLite or PostgreSQL when you need more.

Website and documentation: <https://sourcehaven-bv.github.io/rela/>

Anything with typed records and typed links fits: task and project trackers, content
and knowledge bases, CRMs, inventories, internal tools and documentation. rela handles
ID generation, two-way links, validation, access control, analysis and export.

## Quick Start

```bash
# Create a project
rela init

# Describe your data in schema.yaml (see docs/getting-started.md), then:
rela create project -P name="Website relaunch"
rela create task -P title="Build the landing page"
rela link TASK-001 belongs-to PROJ-001

# Look at it
rela show TASK-001
rela trace path TASK-001 PROJ-001

# Work with a project in a different directory
rela --project=/path/to/project list
export RELA_PROJECT=/path/to/project && rela list
```

## Features

- **Typed graph model** - Entity types, properties, enums and typed relations, checked on every write
- **REST API and web app** - Forms, lists, boards and documents configured in YAML
- **Access control and audit** - Roles, row and field-level visibility, and an audit log of every write
- **Workflows and automation** - Flows, triggers, scheduled tasks, webhooks, mail and Lua scripts
- **MCP Server** - Give AI assistants typed, validated access via the Model Context Protocol
- **Analysis and export** - Find orphans and gaps, trace paths, export views and graphs
- **Storage choice** - Markdown files in git, SQLite or PostgreSQL

## Installation

```bash
go install github.com/Sourcehaven-BV/rela/cmd/rela@latest
```

Or build from source:

```bash
git clone https://github.com/Sourcehaven-BV/rela.git
cd rela
go build -o rela ./cmd/rela
```

## Documentation

| Document | Description |
| -------- | -------- |
| [Getting Started](docs/getting-started.md) | Install rela, define a schema and build a small task tracker |
| [Concepts](docs/concepts.md) | Entities, relations, the schema and the graph |
| [CLI Reference](docs/cli-reference.md) | Complete command reference |
| [Schema Reference](docs/schema.md) | Configure entity types and relations |
| [How To Publish Content with Faces and Worlds](docs/content-states.md) | Give an entity type several content states (draft, published, translations), declare worlds that pick one face per reader, and publish through a guarded copy |
| [Export Guide](docs/export.md) | Export, import, and data integration |
| [Best Practices](docs/best-practices.md) | Maintenance tips and team workflows |
| [Importing structured data with a mapping](docs/mapped-import.md) | Map JSON, YAML, XML or CSV onto entities and relations with a file in imports/, and see the plan first |
| [MCP Server](docs/mcp-server.md) | AI assistant integration via MCP |
| [Data Entry Web App](docs/data-entry.md) | Config-driven web UI for entity management |
| [Lua Scripting](docs/lua-scripting.md) | Programmable automation with embedded Lua |
| [Encrypting a rela repo with git-crypt](docs/git-crypt.md) | Use git-crypt for confidentiality when pushing to untrusted git hosts |
| [Hooks](docs/hooks.md) | Run code when something happens, with one tested recipe per event |
| [Scheduled Tasks](docs/scheduled-tasks.md) | Run Lua scripts on recurring schedules |
| [Audit Log](docs/audit-log.md) | Forensic log of every entity / relation write, as JSONL files or a hash-chained database table |
| [Outbound Mail](docs/mail.md) | Configure outbound email — SMTP, branding, and what best-effort delivery means |
| [PostgreSQL Backend](docs/postgres-backend.md) | Run rela-server and the CLI against PostgreSQL instead of markdown files |
| [Attachment Security: Scanning, MIME Allowlist & Transforms](docs/attachment-security.md) | Virus scanning, a sniffed MIME allowlist, and byte transforms for uploaded attachments |
| [SQLite Backend](docs/sqlite-backend.md) | Run rela against an embedded SQLite database — one file, no server, single process |
| [Security model for rela-server](docs/server-security.md) | Threat model, HTTP defenses, audit attribution, and residual risks for the rela-server data-entry app; how its read-side ACL coverage stands today. |
| [ACL: Authorization Overview](docs/acl-overview.md) | How rela's role-based authorization works end-to-end: from acl.yaml + the graph to a write decision and its audit attribution |
| [ACL: Security Hardening](docs/acl-security.md) | Operator's hardening guide for rela's ACL system: group membership trust, fail-loud boot, audit-isolation invariants |
| [Generated documentation: the rela docs language](docs/rela-docs.md) | Author a deployment manual in Markdown with embedded Lua islands that pull reference fragments (field tables, enum meanings, mermaid lifecycles, relation graphs, role matrices) straight from the schema. |
| [CalDAV: syncing to-dos with Apple Reminders and other clients](docs/caldav.md) | Sync to-do collections two-way with Apple Reminders and other CalDAV clients |
| [CalDAV to-do (VTODO) client compatibility](docs/caldav-clients.md) | Which task apps speak VTODO, and what each does with formatted descriptions |
| [Data Classification](docs/classification.md) | Label what data each field holds in classification.yaml, lint and sync it, and see what each role can read of it |
| [Data Migration](docs/data-migration.md) | Detect schema shape changes and migrate stored content with generated, reviewable migrations |
| [Comments: Annotating Entities, Fields and Text](docs/comments.md) | Enable commenting, control who may comment, and understand how anchors survive edits |
| [Rela Desktop: Documents, Menus and Notifications](docs/desktop.md) | Open projects and single-file .rela documents in the desktop app, and send notifications with desktop.yaml |
| [Driving rela-server from the command line with restish](docs/restish.md) | Call a remote rela-server from the command line, including file uploads, through its OpenAPI spec |
| [A typed TypeScript client from the OpenAPI spec](docs/typescript-client.md) | Generate TypeScript types from a project's own OpenAPI spec and call rela-server with openapi-fetch |
| [Realtime Channels (realtime.yaml)](docs/realtime.md) | Declare channel types, message types, roles, lifecycle, sessions and triggers in realtime.yaml, and how rela checks the file |
| [Flows (flows.yaml)](docs/flows.md) | Declare multi-step processes and entity-change triggers in flows.yaml: states, events, timers, outputs, triggers, and how rela checks the file |
| [Syncing with a remote](docs/remote-sync.md) | Pull entities and relations from another rela with remotes.yaml: credentials, mapping, schedules, rows the source drops, and the status page |
| [Two-way sync with a remote](docs/remote-sync-two-way.md) | Push local changes to a remote: share, conflict rules and clock bounds, retention, the conflict list and how to act on it, and why approval is a workflow |
| [PostgreSQL Scale Check](docs/postgres-scale-run.md) | The PostgreSQL scale that rela checks every week, and how to run the check yourself |
| [Records (time series and ledgers)](docs/records.md) | Declare record types in schema.yaml to store meter readings, events and ledger postings owned by an entity, outside the graph |
| [How To Read the Data as It Stood on a Date](docs/point-in-time-reads.md) | Read a world as it stood at a past instant with ?as_of=, from the API or the web app's date picker, for audits and reviews |
| [Testing and documenting your project](docs/testing.md) | Check a rela project in CI: analyze the data, validate the config and flows, run Lua tests on in-memory worlds, and build manuals whose assertions fail when the docs no longer match the app |

### Tutorials

| Tutorial | Description |
| -------- | -------- |

### Scenarios

| Scenario | Description |
| -------- | -------- |
| [Scenario: Course Curriculum](docs/scenarios/course-curriculum.md) | Course curriculum with outcomes, lessons and assessments |
| [Scenario: DevOps/SRE Runbooks & Infrastructure Operations](docs/scenarios/devops-runbooks.md) | DevOps/SRE runbooks and infrastructure operations |
| [Scenario: Hybrid Project Management](docs/scenarios/project-management.md) | Hybrid project management documentation |

### Examples

| Example | Description |
| -------- | -------- |
| [Ticket tracker — operator handbook](docs/examples/ticket-tracker-manual.md) | A generated operator handbook for the demo ticket tracker, built by `rela-docs` — field tables, a mermaid lifecycle, a role matrix, and an annotated screenshot, all derived from the project's schema so they can't drift. |

## Project Structure

After running `rela init`:

```text
your-project/
├── schema.yaml          # Entity types and relations config
├── entities/            # Markdown entity files (by type)
│   ├── projects/
│   ├── tasks/
│   └── ...
├── relations/           # Markdown relation files
├── templates/           # Optional: templates for new entities/relations
│   ├── entities/        # One template per entity type
│   └── relations/       # One template per relation type
└── .rela/               # Cache (gitignored)
```

## License

AGPL-3.0 - See [LICENSE](LICENSE) for details.
