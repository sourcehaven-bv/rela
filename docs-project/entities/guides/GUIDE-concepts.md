---
id: GUIDE-concepts
type: guide
title: "Concepts"
status: published
order: 2
audience: beginner
summary: "Architecture traceability fundamentals"
---

This document explains the core concepts behind traceability and
how rela implements them.

## What is Traceability?

Traceability is the ability to track relationships between
different levels of artifacts—from high-level requirements down to
implementation components.

```text
Why?          What?           How?              Where?
  │             │               │                  │
  ▼             ▼               ▼                  ▼
Requirement → Decision → Solution → Component
```

Traceability answers questions like:

- **Impact analysis**: "If this requirement changes, what else is affected?"
- **Completeness**: "Is every requirement addressed by a design decision?"
- **Rationale**: "Why does this component exist? What decision led to it?"

## Core Entity Types

### Requirements

Requirements describe what the system must do. They can be:

- **Functional** (FR): Features the system provides
- **Non-functional** (NFR): Quality attributes like performance, security

```bash
rela create requirement -P title="System must authenticate users via OAuth 2.0"
```

### Decisions

Decisions (also called Architecture Decision Records or ADRs) document
significant choices made during design. They should explain:

- The context and problem
- The decision made
- The rationale (why this option was chosen)
- Consequences

```bash
rela create decision -P title="Use JWT tokens for session management"
```

### Solutions

Solutions describe how decisions are implemented at a design level. They bridge
the gap between abstract decisions and concrete components.

```bash
rela create solution -P title="Auth service with Redis-backed token storage"
```

### Components

Components are the concrete, deployable artifacts that realize solutions. These
could be:

- Microservices
- Libraries
- Containers
- Infrastructure resources

```bash
rela create component -P title="auth-service Docker container"
```

## Relations

Relations create the traceability chain by connecting entities.

### Core Traceability Relations

```text
           addresses           implements          realizes
Decision ──────────→ Requirement    Solution ──────────→ Decision    Component ──────────→ Solution
         ←──────────              ←──────────            ←──────────
         addressedBy              implementedBy          realizedBy
```

| Relation     | Meaning                                        |
| ------------ | ---------------------------------------------- |
| `addresses`  | A decision addresses/responds to a requirement |
| `implements` | A solution implements a decision               |
| `realizes`   | A component realizes a solution                |
| `dependsOn`  | An entity depends on another entity            |

### Building a Trace

```bash
# Create the chain
rela create requirement -P title="Users must be authenticated"
rela create decision -P title="Implement OAuth 2.0 with PKCE"
rela create solution -P title="Auth service using OpenID Connect"
rela create component -P title="keycloak-deployment"

# Link them
rela link DEC-001 addresses REQ-001
rela link SOL-001 implements DEC-001
rela link COMP-001 realizes SOL-001
```

### Tracing the Chain

Forward (downstream): "What implements this requirement?"

```bash
rela trace from REQ-001
```

Backward (upstream): "Why does this component exist?"

```bash
rela trace to COMP-001
```

Find the path:

```bash
rela trace path REQ-001 COMP-001
```

## The Metamodel

The metamodel is your project's schema. It defines:

- What entity types exist
- What properties each type has
- What relations are allowed between types

This is stored in `schema.yaml`. See [Metamodel Reference](metamodel.md) for
details.

## Audit Log

Every write rela performs — through any entry point (CLI, MCP, the
data-entry web app, the scheduler, the desktop app) — is recorded as
an append-only JSONL line under `.rela/audit/YYYY-MM-DD.jsonl`. The
log answers "what changed, when, and on whose behalf"; common
questions a user might have:

- **Who changed entity X today?** `jq 'select(.subject.id == "X")' .rela/audit/$(date -u +%Y-%m-%d).jsonl`
- **What did the scheduler do this week?** `cat .rela/audit/*.jsonl | jq 'select(.principal.tool == "scheduler")'`
- **What automation cascaded from my last edit?** Look for records with `triggered_by: "automation:<name>"` near your write.

See [audit-log.md](audit-log.md) for the full record schema, the
`Principal{user, tool}` contract, durability caveats, and operator
concerns (retention, rotation).

## Storage Format

Entities are stored as Markdown files with YAML frontmatter:

```text
entities/
├── requirements/
│   └── REQ-001.md
├── decisions/
│   └── DEC-001.md
└── components/
    └── COMP-001.md
```

Example entity file (`REQ-001.md`):

```markdown
---
id: REQ-001
type: requirement
title: Users must be authenticated
status: accepted
priority: high
---

All users must authenticate before accessing protected resources.

## Acceptance Criteria

- Users can log in with email/password
- Users can use OAuth providers (Google, GitHub)
- Sessions expire after 24 hours of inactivity
```

Relations are also stored as Markdown:

```text
relations/
└── DEC-001--addresses--REQ-001.md
```

This format is:

- **Human-readable**: Easy to review in pull requests
- **Version-controllable**: Works naturally with Git
- **Portable**: No database required

## Quality Analysis

### Cardinality Constraints

Cardinality constraints verify that entities have the required number of
relations. Define constraints in your metamodel:

```yaml
relations:
  addresses:
    from: [decision]
    to: [requirement]
    min_incoming: 1 # Every requirement must be addressed by at least one decision
```

Check constraints with:

```bash
rela analyze cardinality
```

This checks all `min_outgoing`, `max_outgoing`, `min_incoming`, and `max_incoming`
constraints defined on relations.

The maximums are also enforced on write. A write that would give an entity
more edges than `max_outgoing` or `max_incoming` allows is refused. This holds
for the CLI, MCP, Lua scripts, the API, the web UI, CalDAV, automations and
copies. The API answers 422 `cardinality_exceeded` on an entity PATCH, on a
POST of one relation, and on a relation restore from history.

Only new edges are refused. Data that is already over a bound stays readable
and editable, for example from a hand-edited file or a bound added later.
`analyze cardinality` reports it.

Some bulk paths do not check the bounds: `rela import` without `--mapping`,
data migrations, and restoring a soft-deleted entity with its edges. Run `analyze cardinality`
after them.

To re-point a bounded relation, change it in one PATCH. Send the new edges as
`"data": [...]`, or send the old ones in `remove` and the new ones in `add`.
This works on either side: use the inverse name to change the edges from the
target. The removed edges do not count against the bound. On Postgres and
SQLite the change is one transaction, so a failure leaves the edges as they
were. The file and memory stores do not roll back. They create the new edges
before they remove the old ones, so a failure part way leaves an extra edge,
which `analyze cardinality` reports, and never a missing one.

A new edge whose types the relation does not allow is still written, with a
warning. In a re-point, rela writes such an edge first and then makes the rest
of the change. These are two steps, so this case is not atomic on any store:
if the second step fails, the new edge stays as an extra edge.

In CalDAV, moving a to-do to another collection works the same way when the
membership relation allows one edge per to-do. Only a to-do put into a new
collection moves. An edit of a to-do in a collection it has left does not move
it back; the server refuses the membership and keeps the edit.

### Orphan Detection

Orphans are entities with no relations—they're disconnected from the
architecture graph.

```bash
rela analyze orphans
```

Orphans might indicate:

- Forgotten entities that should be linked
- Outdated entities that should be deleted
- Work in progress

### ID Gap Analysis

ID gaps find missing numbers in sequences:

```bash
rela analyze gaps
```

If you have REQ-001, REQ-002, REQ-004, this reports REQ-003 as missing. This
could indicate:

- Deleted entities
- Numbering mistakes

**Note:** Gap analysis only applies to entity types with `id_type: sequential`.
Entity types with `short` (default) or `manual` IDs are excluded since they don't
follow numeric sequences.

### Duplicate Detection

Finds entities with similar titles:

```bash
rela analyze duplicates
```

Duplicates might indicate:

- Redundant requirements
- Entities that should be consolidated

### Cardinality Validation

Cardinality constraints (defined in the metamodel) specify how many relations an
entity should have:

```bash
rela analyze cardinality
```

For example, if the metamodel specifies `min_outgoing: 1` for `addresses`, every
decision must address at least one requirement.

## Best Practices

### Start with Requirements

Begin by documenting your requirements. These are the foundation of
traceability.

### Document Decisions as You Make Them

Don't wait until the end. Document decisions when the context is fresh.

### Use Meaningful IDs

Configure ID patterns that make sense:

- `FR-` for functional requirements
- `NFR-` for non-functional requirements
- `ADR-` for architecture decision records

For some entity types like components or modules, consider using manual IDs
(`id_type: manual` in metamodel) with descriptive names like `auth-service` or
`payment-gateway` instead of auto-generated numbers.

### Run Analysis Regularly

Make `rela analyze all` part of your workflow:

- Before releases
- In CI pipelines
- During architecture reviews

### Keep It Updated

Traceability is only valuable if it's current. When you:

- Add a new component → link it to its solution
- Change a requirement → update affected decisions
- Remove a feature → cascade delete the trace

### Version Control Everything

The Markdown-based storage is designed for Git:

- Review architecture changes in PRs
- Track evolution over time
- Collaborate with your team

## Common Patterns

### Requirement Decomposition

Large requirements can be broken down:

```text
REQ-001 (Parent requirement)
├── REQ-002 (Sub-requirement)
├── REQ-003 (Sub-requirement)
└── REQ-004 (Sub-requirement)
```

Use the `derivedFrom` relation (if configured in your metamodel).

### Component Dependencies

Track which components depend on others:

```bash
rela link COMP-002 dependsOn COMP-001
```

Useful for impact analysis when changing shared components.

### Cross-Cutting Concerns

Some decisions affect multiple requirements:

```bash
rela link DEC-001 addresses REQ-001
rela link DEC-001 addresses REQ-002
rela link DEC-001 addresses REQ-003
```

This is expected and shows how one design choice satisfies multiple needs.
