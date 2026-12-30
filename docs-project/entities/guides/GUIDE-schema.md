---
id: GUIDE-schema
type: guide
title: "Schema Reference"
status: published
order: 4
audience: intermediate
summary: "Configure entity types and relations"
---

The schema defines your project's entity types, properties, and relations.
It's stored in `schema.yaml` at your project root.

> **Renamed from `metamodel.yaml`.** Projects created before the rename still
> work: rela reads `metamodel.yaml` when no `schema.yaml` is present, and warns
> once at startup. Run `rela migrate` to rename the file. The legacy name will
> keep working until a future major version. If both files exist, `schema.yaml`
> is used and the `metamodel.yaml` is ignored — `rela migrate` reports it so you
> can merge and delete it.

## Structure

```yaml
version: "1.0"
iri: "https://example.org/ontology/architecture#"
description: |
  Optional end-user prose describing what this deployment is for. Documentation
  only — surfaced by generated docs; ignored by validation and the write path.

types:
  # Custom enum types

entities:
  # Entity type definitions

relations:
  # Relation definitions
```

`iri:` is the ontology IRI of the schema. It is documentation for other
systems and has no effect on rela. It used to be called `namespace:`. A root
`namespace:` still loads as the IRI, and `rela migrate` renames it when the
value contains a ":". A
`namespace:` key now belongs only in an included file (see
[Namespaces and variants](#namespaces-and-variants)).

Other root-only keys include `transforms:` (export formats, see
[transforms.md](transforms.md)) and `checkers:` (prose checkers, see
[checkers.md](checkers.md)).

## Including Partial Schemas

For larger projects, you can split your schema across multiple files using the
`includes:` key. This keeps each domain's definitions in a focused, manageable file.

### Syntax

```yaml
# schema.yaml
version: "1.0"
iri: "https://example.org/ontology/architecture#"

includes:
  - compliance/controls.yaml
  - risk.yaml

types:
  status:
    values: [draft, proposed, accepted, deprecated]
    default: draft

entities:
  requirement:
    label: Requirement
    id_prefix: REQ-
    properties:
      title:
        type: string
        required: true
```

The `includes:` key is always a YAML list of file paths, resolved relative to the
project root (where `schema.yaml` lives).

### Included File Format

Each included file is a partial schema. It can contain any combination of
`types:`, `entities:`, `relations:` and `validations:`, and an optional
`namespace:`. An included file may not declare `automations:`; rules that run
on a change belong in [`flows.yaml`](flows.md#triggers). It **must not** contain `version:`, `iri:` or
`description:`. Those are deployment-wide, and allowed only in the root
`schema.yaml`.

```yaml
# compliance/controls.yaml
types:
  applicability:
    values: [applicable, not_applicable, partial]

entities:
  control:
    label: Control
    id_prefix: CTL-
    properties:
      title:
        type: string
        required: true
      applicability:
        type: applicability

relations:
  implements_control:
    label: implements
    from: [requirement]
    to: [control]
    inverse: implementedBy

validations:
  - name: controls-need-applicability
    description: "Controls must have applicability set"
    entity_type: control
    then:
      - "applicability!="
    severity: warning
```

### Sharing a model

An include shares schema definitions. To share a working example today, put the
schema, UI configuration, synthetic data and setup instructions in a versioned
example project. Document which rela and UI versions you tested. Keep
credentials and real records out of the example.

Inspect an unfamiliar project as files before opening it with rela. Review
scripts, triggers, scheduled jobs, external commands and access grants. A sample
project can contain executable configuration.

A [model package
design](https://github.com/sourcehaven-bv/rela/blob/develop/tickets/entities/researchs/RES-DX8NU98.md)
is under discussion. The [implementation
plan](https://github.com/sourcehaven-bv/rela/blob/develop/tickets/entities/features/FEAT-39K5JBN.md)
tracks the work. There is no supported package installer or community catalog
yet. To propose a contribution, describe a concrete example and what an operator
should be able to inspect before approving it in [the package
discussion](https://github.com/sourcehaven-bv/rela/issues/390).

### Nested Includes

Included files can themselves include other files:

```yaml
# compliance/controls.yaml
includes:
  - shared/audit-types.yaml

entities:
  control:
    # ...
```

Circular includes are detected and produce a clear error:

```text
circular include detected: schema.yaml → compliance/controls.yaml → shared/audit-types.yaml → compliance/controls.yaml
```

### Diamond Includes

If the same file is reachable from multiple include paths (a "diamond" pattern),
it is loaded only once. This is not an error.

```yaml
# schema.yaml
includes:
  - a.yaml # includes shared.yaml
  - b.yaml # also includes shared.yaml — loaded once, no conflict
```

### Conflict Handling

If the same type, entity, relation, or validation name is defined in more than
one file, loading fails with an error identifying both files:

```text
duplicate entity "control": defined in both compliance/controls.yaml and risk.yaml
```

To resolve conflicts, rename one of the definitions or move it to a shared file.

### Error Messages

| Situation            | Error                                                                                   |
| -------------------- | --------------------------------------------------------------------------------------- |
| Duplicate definition | `duplicate entity "control": defined in both a.yaml and b.yaml`                         |
| Circular include     | `circular include detected: a.yaml → b.yaml → a.yaml`                                   |
| File not found       | `include file not found: missing.yaml (included from schema.yaml)`                   |
| Root-only field      | `included file a.yaml must not contain "version" (only allowed in root schema.yaml)` |

## Standalone schema packages

Create a package in a new directory and inspect it without opening a project.

```bash
rela package new crm ./customer-model
rela package inspect ./customer-model
rela package inspect ./customer-model -o json
```

The starter declares a `crm.item` entity with a manual ID and required title.
Edit the two files in the directory. In `rela-package.yaml`, set `package` to
the schema namespace and `version` to a release such as `0.1.0`. In
`schema.yaml`, use `namespace`, `entities`, `relations` and `types`.

Inspection checks the schema in an isolated project and lists qualified names.
Each file must be a regular file of at most 1 MiB with one YAML document.
Extra files, dependencies and scripts are unsupported.

From the destination project, preview the package against your current schema.
Use a trusted package and review its definitions and the proposed include.
The preview writes nothing. For JSON output add `-o json`.

```bash
rela package install ./customer-model
# Replace DIGEST with the approval printed by the preview.
rela package install ./customer-model --apply=DIGEST
rela doctor
```

The approval covers this destination, the proposed schema, existing includes
and the versioned package content. Repeat the preview if any of them change.
The installer copies the inspected schema to a filename containing its name,
version and SHA-256 digest and adds it to the root `includes` list. Commit
both files together. The filename records the installed content. Loading a
project does not recompute the digest.

Installation refuses an existing destination file, invalid schema or duplicate
definition. It requires a regular `schema.yaml` and a block mapping at the
root. Pause external edits during installation. A lock serializes installers,
and the installer checks the inputs again before replacing the root file.
Other editors do not participate in this lock.

## Namespaces and variants

Two domains often need a type with the same name. An ISMS has tasks, and so
does project management, but their fields differ. Namespaces and variants let
each domain keep its own `task` while sharing what the two have in common.

Both are resolved when the schema loads. After loading, rela sees only
ordinary, fully named types.

### Namespaces

An included file can declare a namespace:

```yaml
# isms.yaml
namespace: isms

entities:
  control:
    label: Control
    id_prefix: CTL-
```

Every name the file declares gets the namespace and a dot as a prefix: the
type above is `isms.control`. This applies to entity types, custom types,
relations, inverse relations and validations.

- The dot is reserved as the namespace separator. A name you declare cannot
  contain one.
- A namespace has one level: `isms`, not `isms.audit`.
- A name inside a file is resolved in that file first, then in the root. In
  `isms.yaml`, `to: [control]` means `isms.control`, and `to: [person]`
  means the root `person` when the file declares no `person` of its own.
- A file can name a type from another namespace by its full name, such as
  `projects.task`.

Folders and URLs use the full name: entities of `isms.control` are stored in
`entities/isms.controls/`, and the API serves them at
`/api/v1/isms.controls/CTL-1`.

### Abstract types and variants

An abstract type describes a shape that several types share. It stores no
entities itself:

```yaml
# schema.yaml
entities:
  task:
    abstract: true
    label: Task
    properties:
      title: { type: string, required: true }
      due: { type: date }
```

A variant is a type in an included file that extends the abstract type:

```yaml
# isms.yaml
namespace: isms

entities:
  task:
    extends: task
    label: ISMS task
    id_prefix: ISMS-
    properties:
      evidence: { type: string }
      title: { description: "What must be done" }
```

`isms.task` inherits every field of `task`. It can add fields (`evidence`)
and change the settings of an inherited field (the description of `title`).
It cannot remove a field. A field that the variant gives another `type:`
starts over from the variant's settings, because the parent's values and
labels belong to the old type. Faces, the property order and query scopes are
inherited the same way. An `id_prefix` on the variant replaces the parent's.

Rules:

- `extends:` can name only an abstract type, and an abstract type cannot
  extend another type.
- An abstract type must have at least one variant, and it cannot have
  aliases. No other type may use an abstract name as an alias or plural.
- Inside the variant's own file, `extends: task` names the root `task`
  even though the variant is also called `task`.

### Naming the abstract type

Wherever a setting can name several types, the abstract name stands for all
of its variants. This holds in every configuration file:

| File              | Settings                                                                                                                                                     |
| ----------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| `schema.yaml`     | relation `from:` and `to:`, validation `entity_type:`, `comments.on:`, world overrides                                                                         |
| `acl.yaml`        | a role's `create:`, `update:`, `delete:`, `convert:`, `rename:`, `read:`, `fields:`, `visible:`, `options:` and `relations:`; ceiling lists, `visible:` and `redact:` |
| `app.yaml` | `available_on.entity_types` on actions and commands, a space's `create:`, pile toggles, `entity_views:`, and a section's per-type field and column maps   |
| `flows.yaml`      | a trigger's `on.entity:`                                                                                                                                       |

When a type-keyed setting names both the abstract type and one of its
variants, the variant's entry wins. This also holds for a role's `fields:`,
`visible:`, `options:` and `relations:` in `acl.yaml`: the abstract entry's
grants never add to a variant entry, so a variant entry written to keep a
field from a role does keep it.

A ceiling's `redact:` is the exception. The variant gets the fields that the
abstract entry redacts as well as its own. When the variant also has its own
ceiling `visible:` list, the redacted fields are removed from that list. A
field that the abstract type redacts therefore stays hidden on every
variant.

A grant on the abstract type covers every variant, including one that a
later include adds. Review `acl.yaml` when you add a variant.

A setting that names a single type, such as a form's or a list's
`entity_type`, a trigger's `create.type` or a conversion's `from:`, cannot
name an abstract type. Loading fails, and the error lists the variants.

At runtime only the variants exist. Asking for the abstract type, for
example `rela list tasks`, returns an error that lists them.

An entity template for a variant falls back to the abstract type's
template: `isms.task` uses `templates/entities/task.md` until
`templates/entities/isms.task.md` exists.

### Conversions between variants

An abstract type can ask rela to generate conversions between its variants:

```yaml
entities:
  task:
    abstract:
      conversions: true
```

rela then generates a conversion from each variant to each other variant,
named `<from>-to-<to>`, such as `isms.task-to-projects.task`. A field is
carried over when both types have it with the same type. A relation the
target type does not allow is dropped. A conversion you write yourself for
the same pair replaces the generated one.

### Variants in the API

`GET /api/v1/_schema` lists only concrete types under `entities`. A variant
carries `namespace` and `extends`. The abstract types are listed under
`abstract`, each with its shared properties and its variants:

```json
{
  "entities": {
    "isms.task": { "label": "ISMS task", "namespace": "isms", "extends": "task" }
  },
  "abstract": {
    "task": { "label": "Task", "variants": ["isms.task", "projects.task"] }
  }
}
```

rela does not use this itself. It is there for systems that integrate with
rela and want to treat all tasks alike.

## Custom Types

Define reusable types that can be used in entity properties. Custom types support
enum values, regex validations, or both.

### Enum Types

Define allowed values for a property:

```yaml
types:
  status:
    values: [draft, proposed, accepted, deprecated, rejected, retired]
    default: draft

  priority:
    values: [critical, high, medium, low]
```

#### Default status

When an entity is created without a `status`, rela sets one only if the schema
declares it. It looks, in order, at:

1. the `status` property's own `default:`;
2. the property's named type's `initial:` (a state machine's entry value);
3. that type's `default:`.

If none is declared, `status` stays unset. rela does not pick the first value
of an enum, and it does not add a `status` to a type that has no `status`
property. A `required: true` status without a default is reported by
validation like any other missing property.

Older rela versions added `status: draft` to every new entity, including types
without a `status` property, and picked the first enum value when no default
was declared. To keep that behaviour for a type, declare the default. To remove
a stray `status` from a type that does not declare one, use a
[`drop_property`](data-migration.md) data migration step.

**The ORDER of `values:` is load-bearing, not just the set.** Lists, views and
sections sort an enum property by each value's position in this list, so
writing the values in workflow order — `todo` before `done`, `critical` before
`low` — gives the right sort for free, instead of the alphabetical order a
plain text comparison would produce.

Two consequences worth knowing before you edit a `values:` list:

- Reordering the values **reorders every list sorted on that property.** That
  is usually what you want, but it is a visible change to existing screens.
- A value that no longer appears in `values:` still sorts — after every
  declared value, and alphabetically among other undeclared ones — so removing
  a value does not hide rows that still hold it.

On the PostgreSQL backend the declared order is compiled into a database index,
which is rebuilt automatically when you change it.

#### Display Labels

Enum values are stored as-is (typically snake_case identifiers). For a
friendlier data-entry UI you can attach an optional human-readable **label** to
any value with a `labels:` map keyed by value:

```yaml
types:
  status:
    values: [draft, in_progress, wont_fix]
    labels:
      in_progress: In Progress
      wont_fix: Won't Fix
```

Labels also work on inline enums:

```yaml
properties:
  status:
    type: enum
    values: [open, in_progress, closed]
    labels:
      in_progress: In Progress
```

Notes:

- **Labels are display-only.** The stored value, the value submitted by forms,
  validation, and badge colours all key on the raw value — only the text shown
  in the data-entry UI changes. A value with no entry in `labels` renders raw.
- Labels are surfaced in the data-entry web UI (select dropdowns, badges across
  lists / detail / kanban, and filter menus). The CLI and the OpenAPI `enum`
  output stay value-based.
- `labels` is optional and backwards compatible: existing schemas with plain
  value lists are unchanged and need no migration.
- When a property references a custom type, labels come from the **custom
  type**; an inline `labels` map on such a property is ignored (mirroring how an
  inline `values` list is ignored there).

#### Value Descriptions

Where `labels:` gives a value its short display text, `descriptions:` gives the
**longer prose meaning** of a value — what it signifies. It is documentation
only (surfaced by generated docs), keyed by value like `labels:`:

```yaml
types:
  ticket-status:
    values: [open, in_progress, closed]
    labels:
      in_progress: In progress
    descriptions:
      open: A newly filed ticket that no one has started yet.
      in_progress: Someone is actively working on the ticket.
      closed: The ticket is finished; no further work is expected.
```

- `descriptions` is optional and independent of `labels`: a value may have
  either, both, or neither. It never affects storage, validation, or forms.
- Distinct from the type-level `description:` scalar (which documents the type as
  a whole); `descriptions:` documents each individual value.

### State Machines (transitions)

An enum custom type becomes a **state machine** when it declares `transitions:` —
the legal value→value moves. Instead of any value changing to any other, only the
declared edges are allowed; the write path rejects an undeclared move (`422`), and
each edge can additionally require an ACL permission (`guard`, `403`) and/or a data
precondition (`when`, `422`).

```yaml
types:
  ticket-status:
    values: [todo, doing, review, done]
    initial: todo # the only value a newly created entity may enter at
    transitions:
      - from: todo
        to: doing
        label: Start progress # optional: names the MOVE (an action verb)
        help: Move here once someone picks up the ticket. # optional: why/when
      - from: doing
        to: review
        label: Send to review
      - from: review
        to: done
        guard: close # requires the `close` ACL permission
        when: 'count_relations(entity, "reviewed-by") > 0' # precondition
      - from: review
        to: doing
        label: Reopen
```

| Field | Meaning |
| ----- | ------- |
| `from` / `to` | Source and target values; both must be declared in `values`. |
| `initial` | The only value a **create** may set (else `default`). New entities are pinned to it — a create cannot enter a guarded mid-lifecycle state. |
| `guard` | An ACL permission the acting principal must hold for the move. Enforced on served paths; inert on a direct CLI write with no policy. |
| `when` | A predicate (same language as validations, evaluated against the entity + graph) that must hold for the move. |
| `label` | **Optional** display text for the move (the *action*, e.g. "Start progress"), used by the data-entry status control. Display-only — the stored value is still `to`. Absent → the UI falls back to the target value's display label, then the raw value. |
| `help` | **Optional** longer prose explaining *why or when* a user would make this move, beyond the short `label`. Documentation only — surfaced by generated docs, ignored by enforcement. |

The data-entry UI reads these to render a **status control** that offers only the
moves the current user can perform right now (see the `_transitions` affordance in
the [data-entry API reference](data-entry/api-reference.md)). `transitions` is
optional and backwards compatible: an enum type without it keeps the historical
"any value may change to any other" behavior.

A property that is unset has no state. Every move from an unset value is
refused, also the move to the `initial` value. To give existing entities a
value, for example after adding `transitions:` to a type in use, set it with
a [data migration](data-migration.md).

rela runs a state machine as a *headless flow*: a flow whose state is the
property itself, with no run. `rela flow show` lists it as
`schema.<type name>`, and `rela flow show schema.ticket-status` prints it as a
Mermaid state diagram. See [Flows](flows.md#checking-the-file).

### Regex Validations

Define validation patterns with user-friendly error messages. Multiple patterns
can be combined—all must pass for a value to be valid:

```yaml
types:
  semver:
    description: "Semantic version number"
    validations:
      - pattern: '^\d+\.\d+\.\d+$'
        error: "Must be valid semver (e.g., 1.2.3)"

  rrule:
    description: "iCal recurrence rule (RFC 5545)"
    validations:
      - pattern: "^FREQ=(YEARLY|MONTHLY|WEEKLY|DAILY)"
        error: "Must start with valid FREQ"
      - pattern: "^(?!.*COUNT=.*UNTIL=)"
        error: "Cannot specify both COUNT and UNTIL"

  email:
    validations:
      - pattern: "^[^@]+@[^@]+\\.[^@]+$"
        error: "Must be a valid email address"
```

Each validation requires:

| Field     | Description                                             |
| --------- | ------------------------------------------------------- |
| `pattern` | Regex pattern that values must match                    |
| `error`   | User-friendly error message shown when validation fails |

**Benefits of multiple simple patterns vs one complex regex:**

- Each pattern has its own clear error message
- Users see exactly which validation failed
- Patterns are easier to write and maintain
- No mega-regex with opaque errors

### Empty Values

- **Enum types**: Empty string is not a valid value (fails validation)
- **Regex-only types**: Empty strings skip validation (let `required` handle it)
- **List properties**: Each item in the list is validated independently

### Reserved Type Names

The following names are reserved for built-in property types and cannot be used as custom type names:

- `string` - Free-form text
- `date` - Date values
- `datetime` - Time-bearing instants (date + time)
- `integer` - Whole numbers
- `decimal` - Exact decimal numbers
- `boolean` - True/false values
- `enum` - Inline enumeration (use `values:` directly in property definition)

Attempting to define a custom type with a reserved name will produce an error:

```text
cannot define custom type "string": name is reserved for built-in type
```

### Names starting with `_`

Names that start with `_` are reserved for types, relations and properties
that rela defines itself, such as the records it keeps for flows. A schema
that declares an entity type, alias, property, relation type, inverse or
relation property whose name starts with `_` does not load:

```text
entity type "_run": names starting with "_" are reserved for rela
```

## Entity Types

Each entity type defines:

| Field              | Description                                                                     |
| ------------------ | ------------------------------------------------------------------------------- |
| `label`            | Display name                                                                    |
| `label_plural`     | Plural display name. See [Plural label](#plural-label) below.                   |
| `description`      | Documentation explaining intent and usage (optional)                            |
| `notice`           | Shown with every entity of the type. See [Entity notice](#entity-notice).       |
| `aliases`          | Alternative names for CLI (e.g., `req` for `requirement`)                       |
| `id_type`          | `short` (default), `sequential`, or `manual` - controls ID generation           |
| `id_prefix`        | Single ID prefix (e.g., `REQ-`)                                                 |
| `id_prefixes`      | Multiple ID prefixes (e.g., `["DEC-", "ADR-"]`)                                 |
| `properties`       | Property definitions                                                            |
| `default_sort`     | Default sort order for list views                                               |
| `color`            | Fill color for graph visualizations (hex or named)                              |
| `border_color`     | Border color for graph visualizations                                           |
| `display_property` | Property whose value names the entity. See [Display name](#display-name) below. |

### Plural label

Set `label_plural` when the plural is not the label plus "s", for example
`label: Person` with `label_plural: People`. Navigation groups and the API
reference fall back to the label plus "s".

The data-entry app uses `label_plural` only when it is set. An empty list then
says "No People found." and the search box reads "Search People...". Without
it, an empty list says "Nothing found." and the search box reads "Search...",
so these never show a wrong plural such as "Persons". A list's own
`empty_message:` replaces the empty list text.

### Display name

Every entity type has a *primary property* — the property whose value
is the entity's display name. When unset, rela picks one
automatically: it checks `title`, `name`, `label` in that order (when
each is a required string property), then falls back to any required
string property (alphabetical), then to the entity ID. That works for
English schemas but is brittle for non-English ones — the priority
list never matches Dutch `naam` or `titel`, so the fallback runs, and
the choice silently flips if a second required string property is
added later.

Set `display_property` explicitly to make the choice load-bearing:

```yaml
entities:
  applicatie:
    label: Applicatie
    display_property: naam
    properties:
      naam:
        type: string
        required: true
```

**Allowed types.** The named property must be `string`, `integer`,
`boolean`, or `enum` (custom enum-like types are accepted). `date`,
`datetime`, `file`, `rrule`, and list-typed (`list: true`) properties are
rejected at schema-load time — their default rendering produces
strings nobody designed as a display name (e.g. `"2026-04-25 00:00:00
+0000 UTC"`, `"[a b c]"`).

**Runtime behavior.** Non-string values (integers, booleans, enum
values) are stringified via `fmt.Sprintf("%v", val)`. The display
falls back to the entity ID when the value is empty, missing, or
`nil`.

**Templates.** When `display_property` contains a `{`, it is a
template: each `{propname}` placeholder is replaced with that
property's value, and literal text (spaces, commas) passes through.
This composes a display name from several fields:

```yaml
entities:
  persoon:
    label: Persoon
    display_property: "{voornaam} {tussenvoegsel} {achternaam}"
    properties:
      voornaam: { type: string }
      tussenvoegsel: { type: string }
      achternaam: { type: string, required: true }
```

renders `"Jeroen Vloothuis"` — and `"Jan van der Berg"` for someone
with a `tussenvoegsel`. Consecutive whitespace collapses to one space
and the result is trimmed, so an empty middle field doesn't leave a
double space. The ID fallback applies only when the rendered result is
empty after trimming — a template with literal text (e.g. `"Mr.
{achternaam}"`) always renders that text, so it never falls back to the
ID even when every placeholder is empty. Each placeholder must name a
defined property of an allowed type (same rules as above), checked at
load. A template names no single primary property, so it is
display-only — it isn't a target for writing values.

**Validation.** A typo, whitespace mistake, list-typed reference,
disallowed type, or a malformed template (unclosed `{`, empty `{}`, or
a placeholder naming an undefined property) fails schema-load with a
diagnostic naming the entity, the offending value, and the available
properties.

How the data-entry app surfaces the display name across lists, cards,
breadcrumbs, and related-entity links is documented in
[GUIDE-data-entry.md → Display names](data-entry.md#display-names).

### ID Types

Entity IDs can be auto-generated or manually specified:

| Type         | Description                   | Example IDs                     |
| ------------ | ----------------------------- | ------------------------------- |
| `short`      | Random base36 IDs (default)   | `REQ-a3f8`, `REQ-k2m9`          |
| `sequential` | Auto-incremented numeric IDs  | `REQ-001`, `REQ-002`, `DEC-003` |
| `manual`     | Manually specified string IDs | `auth-module`, `user-service`   |

**Short IDs** (default):

- Automatically generated random base36 strings
- Format: `PREFIX-XXXX` (e.g., `REQ-a3f8`)
- Compact and collision-resistant
- Excluded from gap analysis (no sequence to track)

**Sequential IDs**:

- Auto-incremented numeric suffix
- Format: `PREFIX-NNN` (e.g., `REQ-001`)
- Gap analysis detects missing numbers in sequences

**Manual IDs**:

- Require `--id` flag when creating entities
- No automatic generation
- Excluded from gap analysis

```yaml
entities:
  # Short IDs (default behavior)
  requirement:
    label: Requirement
    id_prefix: REQ-
    id_type: short  # State it explicitly: an entity with no id_type is
                    # treated as legacy syntax and refused at load.

  # Sequential IDs for numbered tracking
  decision:
    label: Decision
    id_prefix: ADR-
    id_type: sequential

  # Manual IDs for components/modules
  component:
    label: Component
    id_type: manual
    # id_prefix not needed for manual IDs
    properties:
      name:
        type: string
        required: true
```

Creating entities:

```bash
# Short ID (default, auto-generated)
rela create requirement -P title="User authentication"
# Creates REQ-a3f8

# Sequential ID (auto-incremented)
rela create decision -P title="Use PostgreSQL for persistence"
# Creates ADR-001

# Manual ID (requires --id)
rela create component --id auth-service -P title="Authentication Service"
# Creates auth-service
```

### Entity Descriptions

Add a `description` field to document the intent and usage of an entity type. Descriptions
support markdown and are surfaced in the data-entry UI via help modals:

```yaml
entities:
  decision:
    label: Decision
    description: |
      A decision records an important architectural choice and its rationale.

      Use decisions when:
      - Making technology choices (frameworks, databases, etc.)
      - Defining patterns or conventions
      - Resolving requirement conflicts

      Each decision should address one or more requirements.
    properties:
      # ...
```

In the data-entry UI, a help icon (?) appears next to the entity form title. Clicking it
opens a modal showing the entity description, all properties with their descriptions, and
available relations with cardinality constraints.

### Entity notice

Set `notice` to tell everyone who meets an entity of a type one fixed fact
about the type, such as that it is deprecated:

```yaml
entities:
  work_package:
    label: Work package
    notice: Work packages are deprecated. Create a Project instead.
    properties:
      # ...
```

A `description` explains a type to someone who looks it up. A `notice` is
for someone who did not look: it appears wherever the type is used.

- `/api/v1/_schema` serves it as `notice` on the entity type, for a client
  to show on the entity's page, before the face notes of
  [content states](#declaring-faces), and on its create and edit forms.
- The MCP `schema` tool lists it with the type. A `create_entity` or
  `update_entity` result for the type carries a `NOTICE:` section after any
  warnings, and a `convert_entity` result into the type carries `notice`.
- `rela schema entities` and `rela schema entity <type>` print it.

The notice is plain text on one line, at most 500 characters. Braces show as
written: unlike `faces.<name>.messages.notice`, it has no placeholders,
because it is about the type and not one entity. A schema fails to load when
a notice is longer, starts or ends with a space, or holds a line break or an
invisible or control character.

A variant inherits the notice of its [abstract type](#abstract-types-and-variants).
It may replace the notice with its own, but cannot remove it.

A notice only informs. It does not stop anyone creating entities of the type.
To stop that, remove the create grant in `acl.yaml`.

For a notice that depends on one entity, such as "this is a draft", declare
[content states](#declaring-faces) and use `faces.<name>.messages.notice`.

### Entity Styling

Customize how entity types appear in graph visualizations with `color` and `border_color`:

```yaml
entities:
  risk:
    label: Risk
    id_prefix: RISK-
    color: "#FFEBEE" # Light red fill
    border_color: "#C62828" # Dark red border
    properties:
      # ...

  control:
    label: Control
    id_prefix: CTL-
    color: "#E8F5E9" # Light green fill
    border_color: "#2E7D32" # Dark green border
    properties:
      # ...
```

Colors can be specified as:

- Hex codes: `#FF5722`, `#4CAF50`
- Named colors: `red`, `green`, `lightblue`

These colors are used in:

- `rela graph` DOT output
- `rela schema --graphviz` visualization
- Data-entry graph views

### Example Entity Type

```yaml
entities:
  requirement:
    label: Requirement
    aliases: [req]
    id_prefix: REQ-
    properties:
      title:
        type: string
        required: true
      description:
        type: string
      status:
        type: status # References custom type above
        required: true
      priority:
        type: priority
```

### Property Types

| Type       | Description                                   | Filter Operators                    |
| ---------- | --------------------------------------------- | ----------------------------------- |
| `string`   | Free-form text                                | `=`, `!=`, `=~` (regex), glob (`*`) |
| `date`     | Date value (ISO 8601 by default)              | `=`, `!=`, `<`, `<=`, `>`, `>=`     |
| `datetime` | Time-bearing instant (RFC3339, stored as UTC) | `=`, `!=`, `<`, `<=`, `>`, `>=`     |
| `integer`  | Whole number                                  | `=`, `!=`, `<`, `<=`, `>`, `>=`     |
| `decimal`  | Exact decimal number, such as a price (see [Decimal numbers](#decimal-numbers)) | `=`, `!=`, `<`, `<=`, `>`, `>=` |
| `boolean`  | True or false                                 | `=`, `!=`                           |
| `enum`     | Inline enum with `values`                     | `=`, `!=`, `=~` (regex)             |
| `file`     | File attachment (stored under `attachments/`) | N/A                                 |
| `external_ref` | Link to the entity's counterpart in another system (see [External refs](#external-refs)) | N/A |
| `rows`     | A short, ordered list of typed rows stored on the entity (see [Rows](#rows)) | N/A |
| `<custom>` | Reference to a type defined in `types:`       | `=`, `!=`, `=~` (regex)             |

### Property Options

| Option           | Description                                                                           |
| ---------------- | ------------------------------------------------------------------------------------- |
| `label`          | Human-readable property name shown on generic entity detail pages; the property key remains the data identity |
| `required: true` | Property must be provided                                                             |
| `default`        | Default value for the property                                                        |
| `format`         | Date format (Go layout string, e.g., `2006-01-02`)                                    |
| `description`    | Documentation for the property                                                        |
| `display`        | How the value is shown, such as `{currency: EUR}`, `{link: true}`, `{link: true, link_text: Website}` or `{image: true}` (see [Display formats](#display-formats)) |
| `list: true`     | Allow multiple values (multi-select for enum types)                                   |
| `computed`       | Pure entity-local expression materialized on every write; the property is read-only   |
| `rollup`         | Summary of related entities, computed on read per reader; see [Roll-up properties](#roll-up-properties) |
| `sequence`       | A number such as `INV/2026/0042` that rela assigns on create; see [Sequence properties](#sequence-properties) |
| `unique: true`   | Natural key: no two entities of the type may share a non-empty value (write-time 422; find pre-existing dups with `rela analyze unique`). On a type declaring `faces:` the constraint holds **per face**: two entities may not share a value within one face, while two faces of the same entity never collide with each other. Only for string-valued properties (`string`, `date`, `datetime`, `enum`, custom types) — not `list`, and not `integer`/`decimal`/`boolean`/`file`. On the PostgreSQL backend this is additionally enforced by an automatically-maintained database index, so it holds even under concurrent writers ([details](postgres-backend.md#derived-schema-unique-constraints)). |
| `min` / `max`    | For `integer` and `decimal` properties: the lowest and highest allowed value, inclusive (see [Integer ranges](#integer-ranges-min-and-max)) |
| `scale`          | For `decimal` properties: the most digits allowed after the point (see [Decimal numbers](#decimal-numbers)) |
| `max`            | For `file` properties: max attachments (default 1)                                    |
| `accept`         | For `file` properties: narrow the MIME allowlist (e.g. `[application/pdf]`); an image property accepts only image types |
| `scan_cmd`       | For `file` properties: the scan command (array args); configuring it enables scanning |
| `scan: off`      | For `file` properties: opt out of scanning despite a global `scan_cmd`                |
| `transform`      | For `file` properties: ordered byte transforms, each `{cmd: [...]}` or `{image: {...}}` |
| `system`         | For `external_ref` properties: the external system's name (required)                 |
| `sync: true`     | For `external_ref` properties: a sync connector manages this link                     |

### External refs

An `external_ref` property links an entity to its counterpart in another
system, such as a Basecamp to-do or a Jira issue. Its value is an object with
an `id` and an optional `url`:

```yaml
entities:
  ticket:
    properties:
      title: { type: string }
      basecamp:
        type: external_ref
        system: basecamp
        sync: true
```

```yaml
# entities/ticket/TKT-1.md front matter
basecamp:
  id: "7012345"
  url: https://3.basecamp.com/1/buckets/2/todos/7012345
```

Rules:

- `system` is required. It is at most 63 characters: lowercase letters,
  digits, `.`, `-` and `_`, starting with a letter or digit. The sync base
  is the version tag `sync/<system>`, so the name must be a valid tag
  segment.
- A type declares each system at most once. A `(system, id)` pair is unique
  across every type that declares the system, within one face. The write
  path refuses a duplicate with a 422, and an entity in the trash still
  holds its id. On PostgreSQL a database index backs the rule per type.
  `rela analyze unique` reports duplicates already in the data.
- The `id` is a non-empty string of at most 256 bytes of valid UTF-8. It
  may not hold control characters, invisible format characters such as a
  right-to-left override or a zero-width space, or other non-printable
  characters. Quote a numeric id in YAML. The `url`, when present, must be
  `http` or `https`.
- An empty object `{}` is refused. To clear a ref, remove the property.
- An external ref cannot be `list`, `unique`, `required`, `computed`, have a
  `default`, `values` or `format`, be the type's display property, be a
  trigger's `on.property`, or appear on a relation. A trigger whose `set` or
  `create` properties name a ref is refused at load.
- `sync: true` is refused on a type with `faces:`.
- Only operator-authored Lua scripts (actions, schedules, trigger
  scripts and `rela script`), data migrations and imports write a ref. MCP
  `lua_eval` and `lua_run` cannot. The data-entry app shows it as a link and
  never edits it, a restore of a deleted entity from the data-entry app
  refuses one (`rela restore` keeps it), and a copy or duplicate leaves it
  out. Exports and table cells show the id.
- Changing `system` is a change that needs a migration, because it changes
  what the stored ids mean.
- When a `string` property becomes an `external_ref`, `rela migrate gen`
  drafts a Lua step that takes the old string as the id. Check that guess
  before you run it.

`sync: true` needs version history, so only the SQLite and PostgreSQL builds
support it. `rela-server`, the desktop app and `rela scheduler` refuse to
start with a sync ref on the file backend; other commands still open the
project. See [Sync connectors](lua-scripting.md#sync-connectors) for the
connector loop.

### Computed properties

A property may derive its value from other properties on the same entity:

```yaml
entities:
  risk:
    properties:
      impact: { type: integer }
      likelihood: { type: integer }
      score:
        type: integer
        computed: entity.impact * entity.likelihood
      label:
        type: string
        computed: entity.category .. ": " .. entity.name
```

The expression uses rela's strict, typed Lua-compatible expression language,
not the full Lua runtime. It has no statements, loops, dynamic property access,
store/relations, network or filesystem access. Supported value constructs are
scalar literals, `entity.<property>` reads, checked integer arithmetic, string
concatenation (`..`), value selection with `and`/`or` (below), and the pure
expression functions documented under
[trigger conditions](flows.md#trigger-conditions), including `today`, `date_add`,
`days_between`, and `rrule_next`.

#### Choosing a value with `and`/`or`

There is no `if` expression. As in Lua, `c and x or y` chooses a value: `x`
when `c` is true, otherwise `y`. This maps one enum to another or a number to a
band:

```yaml
level:
  type: assurance # enum: low, medium, high
  computed: >-
    (entity.method == 'password_otp' and 'medium')
    or ((entity.method == 'passkey' or entity.method == 'hardware_key') and 'high')
    or 'low'
band:
  type: integer
  computed: entity.score >= 80 and 3 or entity.score >= 50 and 2 or 1
```

The rules:

- `c and x` gives `x` when `c` is true and nil when it is false. `c` must be a
  boolean, and it must have a value: when `entity.flag` is unset,
  `entity.flag and 'on' or 'off'` is an evaluation error, which rejects the
  write. Compare instead: `entity.flag == true and 'on' or 'off'`.
- `x or y` gives `x` unless `x` is nil. `entity.nickname or 'anonymous'`
  supplies a default for a missing property. An empty string is a value, not
  nil.
- `x` and `y` must have the same type: string, number, integer or date. With
  boolean operands `and`/`or` are ordinary logic, so a boolean cannot be chosen.
  String literals for a date property follow the property's `format:`.
- **A nil value falls through.** In `c and entity.opt or 'low'`, a missing `opt`
  gives `'low'` even when `c` is true. Write `c and (entity.opt or 'none') or
  'low'` when that matters.

The same form works in conditions and `--filter`, for example
`(entity.priority > 4 and 'high' or 'low') == 'high'`. Keep the parentheses:
`and`/`or` bind more loosely than `==`, so without them the comparison
applies to `'low'` only.

Dependencies are inferred from the compiled expression. Computed properties may
depend on other computed properties; rela evaluates them in dependency order.
A self-reference or indirect cycle is a schema-load error. The expression's
static result type must match the property's declared type. For an enum
property, every string literal the expression can produce must be one of the
enum's values; `'hgh'` in a branch is a schema-load error, not a failed write.
Other checks, such as a custom type's `validations:`, still apply when the value
is written. Computed list and
file properties are not supported, and `default` cannot be combined with
`computed`.

Computed values are materialized during every entity create, update, patch and
history restore. They are stored and indexed exactly like authored properties, so
normal filtering, sorting, search and views require no special syntax. Attempts
to set or unset them through the CLI, MCP, Lua or data-entry API are rejected;
data-entry reports `_fields.<name>.writable: false` and renders the value as
read-only.

`today()` and similar clock-dependent expressions capture **write time**. A
stored value does not advance merely because time passes.

Changing `computed` changes the schema-shape hash and reports drift because
existing materialized values need recomputation. `rela migrate gen` drafts a
declarative step for the affected entity type:

```yaml
- recompute_computed: {entity: risk}
```

The step recomputes the complete computed-property graph in dependency order,
including downstream values, for every entity of that type.

Compiled expressions also report SQL portability as groundwork for future
database-side evaluation. Property reads, arithmetic and concatenation are
portable; host-only functions such as `rrule_next` keep working on writes but
mark that program non-portable. Portability never changes expression semantics.

Computed expressions run against the raw write candidate, including properties
that may be hidden from a reader by field ACL. Treat the computed property's own
visibility as a disclosure decision: a broadly visible derived value can reveal
information about a more restricted source field.

### Sequence properties

A sequence property holds a number that rela gives to an entity when it is
created, such as an invoice number:

```yaml
entities:
  invoice:
    properties:
      number:
        type: string
        sequence:
          format: "INV/{year}/{number:4}"
          reset: year
          time_zone: Europe/Amsterdam
```

The first invoice of 2026 gets `INV/2026/0001`, the next one `INV/2026/0002`.
The first one of 2027 gets `INV/2027/0001`.

| Option | Meaning |
|---|---|
| `format` | Required. Text with one `{number}`, or `{number:4}` for at least four digits. It also holds the date parts of the `reset` period: `{year}`, `{month}` and `{day}`, the date of creation. |
| `reset` | When the number starts again at 1: `never` (default), `year`, `month` or `day`. The format must show exactly that period, so `month` needs `{year}` and `{month}`, and `never` has no date. |
| `time_zone` | The time zone that decides the date, such as `Europe/Amsterdam`. The default is UTC. |

rela assigns the number, so nobody else can:

- On create, leave the number out. On a full update, omit it or return the
  stored value unchanged. rela refuses a different number.
- A clone, a copy to a new entity and a conversion each get a number of their
  own. Restoring an old version keeps the current number.
- A dry run or a proposed change uses no number. The number is assigned when
  the change is applied.
- A number is unique within its type without `unique: true`.

A [computed property](#computed-properties) may read the number. The number is
still unset in a dry run and when rela first checks a create, so give it a
fallback: `(entity.number or "") .. " " .. entity.title`.

An import may bring its own numbers. When the next number is already in use,
rela continues after the highest one.
The search ignores numbers with more than
30 digits in total or more than 15 significant digits.

What happens to a number after its entity is deleted depends on the storage:

- **PostgreSQL and SQLite** remember the last number, so it does not return. A
  create that fails uses no number. The numbers therefore have no gaps when
  they are given out; deleting an entity does leave one.
- **Markdown files** keep no record. The next number is one more than the
  highest number in the files, so deleting the newest entity frees its number.
  Two branches can give out the same number; `rela analyze unique` finds this
  after a merge.

A sequence needs `type: string`. It cannot be combined with `required`,
`default`, `format`, `list`, `values`, `computed` or `rollup`, and a type with `faces:`
cannot have one. Text next to `{number}` may not be a digit, so
`{year}{number}` is refused and `{year}-{number}` is fine.

A number can reveal how many entities came before it. Use `visible:` to hide
the field from readers who must not see the number.

Changing the format affects new entities only. In a project of Markdown
files, rela starts at 1 if no stored numbers match the new format.
To number entities that already exist, use the
[`assign_sequence`](data-migration.md) migration step.

### Roll-up properties

A roll-up property summarizes the entities related to an entity, such as how
many valid pieces of evidence a control has, or the result of its latest test.
rela computes the value each time the entity is read, with the reader's access.
The value is never stored.

```yaml
types:
  testresultaat:
    values: [geslaagd, gefaald]

entities:
  maatregel:
    properties:
      bewijs_aantal:
        type: integer
        rollup: { via: evidencedBy, count: true, where: { status: geldig } }
      laatste_testresultaat:
        type: testresultaat
        rollup: { via: testedBy, pick: resultaat, latest_by: datum }
  risico:
    properties:
      open_behandelplannen:
        type: integer
        rollup: { via: treatedBy, count: true, where: { afgerond: "false" } }
```

| Key         | Meaning                                                                                       |
| ----------- | --------------------------------------------------------------------------------------------- |
| `via`       | One relation, or a list of up to three. A name walks from → to; an `inverse` walks to → from |
| `type`      | The related type, when the last relation's far side names several                             |
| `where`     | Keep only related entities whose properties equal these values (enum, string, boolean, integer). A value equal to the property's schema default (its `default:`, or its custom type's `initial:` or `default:`) also keeps entities on which the property is unset or empty (missing, null, an empty string or an empty list). On a path, it filters the far end only |
| `count`     | The number of related entities. The property must be `integer`                               |
| `exists`    | Whether there is at least one. The property must be `boolean`                                 |
| `min`/`max` | The lowest or highest value of an `integer` or `date` property; same type. Not yet `decimal`  |
| `sum`       | The exact total of an `integer` or `decimal` property; the roll-up has the same type          |
| `avg`       | The mean of an `integer` or `decimal` property, as a `decimal` (see below)                    |
| `latest_by` | With `pick`: the `pick` value of the entity with the latest `date` here                       |
| `body_tasks` | `done`, `open` or `total`: the task lines in the entity's own body (see below). No other key |
| `rows`      | A [rows](#rows) property of the entity itself, with `count` or `sum` (see below)              |

Declare exactly one function. `pick` must have the roll-up's declared type.
A roll-up reads another roll-up only through a `condition:` (see "Roll-up
over roll-up" below). It cannot be
`required`, `list`, `unique`, `computed`, have a `default`, or be a file. The
schema fails to load when a roll-up names an unknown relation or property, or
when a type does not match. `min`, `max` and `latest_by` take a `date` only in
the default `YYYY-MM-DD` format, and no `datetime`: rela orders these values as
text, and only that date format sorts as text in time order.

**Average.** `avg` divides the total of the values by their number. Only the
related entities the reader may read count, and only when the reader may see
the value. A value the property's type cannot read, or no value, does not count.
With nothing to count the roll-up has no value. The roll-up must be `decimal`.
Its value has the roll-up's own `scale` digits after the point when it declares
one; otherwise the averaged property's `scale` plus two, or two for an
`integer`. So a `decimal` property needs a declared `scale` when the roll-up has
none, and the number of digits never changes with the values averaged. The last
digit is rounded half away from zero. An avg over records follows its own rule,
below.

```yaml
gemiddelde_kosten:
  type: decimal
  rollup: { via: treatedBy, avg: kosten }  # kosten: {type: decimal, scale: 2}
```

**Over records.** A roll-up can read the rows of a [record type](records.md)
owned by the entity instead of related entities. `records` names the record
type; `latest`, `sum` or `avg` names one `integer` or `decimal` field of it;
`window` keeps the rows of the last `30d` (hours, days, weeks or years, as in a
retention). It cannot be combined with `via`, `where` or the relation
functions. `sum` and `latest` have the field's type, `avg` is a `decimal`. A
`decimal` field needs a declared `scale`, so a value does not change with the
other entities on the page. A window ends now: rows dated later do not count.

```yaml
saldo:
  type: decimal
  rollup: { records: boeking, sum: bedrag, window: 30d }
```

The rows are as visible as their owner, so a hidden owner's rows never reach
a value. A page of entities costs one record read per roll-up, whatever its
size. An entity without rows has no value.

**Over rows.** A roll-up can read a [rows](#rows) property of the entity
itself. `rows` names the property; `count: true` counts the rows (the roll-up
is `integer`), and `sum` names an `integer` or `decimal` field (the roll-up
has the field's type). It cannot be combined with `via`, `type`, `where`,
`records` or `window`. A sum over rows with no value in the field has no
value. The roll-up has a value only where the reader may see both the roll-up
and the rows property. A list cannot filter or sort on it.

```yaml
total_grams:
  type: decimal
  rollup: { rows: ingredients, sum: grams }
```

A sum over rows can weigh each row. `times` names one row field, or a list of
up to three, that each row's sum field is multiplied by before the rows are
added up. `scale` names a stored `integer` or `decimal` property of the same
entity that the total is multiplied by. A row that lacks the sum field or a
`times` field does not count. Without a `scale` value the roll-up has no
value. The roll-up is `decimal` when any of these fields is `decimal`, and
`integer` otherwise. Decimals multiply exactly. An `integer` total too large
for a 64-bit integer has no value. The reader must also be able to see the
`scale` property.

```yaml
cost:
  type: decimal
  rollup: { rows: ingredients, sum: price, times: quantity, scale: servings }
```

**Over the body's tasks.** A roll-up can count the task lines in the entity's
own markdown body. `body_tasks` names the count: `done`, `open` or `total`.
The property must be `integer`, and `body_tasks` cannot be combined with any
other key. A task line is a list item (`-`, `*`, `+`, `1.` or `1)`) whose text
starts with `[ ]` (open) or `[x]` or `[X]` (done), at any indentation, so
nested tasks count. Lines inside a fenced code block (` ``` ` or `~~~`) do
not count. A code block indented by four spaces is not recognized, because
under a list item the same indentation is a nested task.

```yaml
entities:
  todo:
    properties:
      title: { type: string }
      tasks_done:
        type: integer
        rollup: { body_tasks: done }
      tasks_total:
        type: integer
        rollup: { body_tasks: total }
```

The count follows the body: it has a value only where the reader may read the
body. A reader who cannot read the entity gets no value, an entity whose body
is encrypted and unreadable has none, and a `visible:` grant on the roll-up
property hides it like any other property. A page of entities costs one body
read per page, whatever its size, and only the page's rows are read. A list
can show the count as a column (`columns: [title, tasks_done, tasks_total]`),
but a list cannot filter or sort on it: that would read the body of every
entity of the type, so the request is refused with `400`.

**Paths.** `via` can name a list of relations. The roll-up then follows each
relation in turn and summarizes the entities at the far end. A requirement
that refers to ISO controls can ask whether any active measure implements one
of them:

```yaml
entities:
  nalevingseis:
    properties:
      gedekt:
        type: boolean
        rollup:
          via: [verwijst_naar, wordt_geimplementeerd_door]
          exists: true
          where: { status: actief }
```

Each relation must start from the type where the previous one ended. Every
relation except the last must have one far type; `type:` picks the far type of
the last one. A far entity reached along several paths counts once. `where`
filters the far entities only; the entities in between are filtered only by
access. A path has at most three relations, because each relation adds a join
and the number of rows to join grows with the fan-out of every step. The schema
fails to load when a path is longer, names an unknown or content-scoped
relation, or has a step that does not start where the previous one ended.

**Along a path (`along:`).** An `along:` roll-up walks a path and summarizes
every entity it passes, not only the entities at the far end. Use it for
inherited state, such as "a group or a folder above this action is on hold".

```yaml
entities:
  action:
    properties:
      held:
        type: boolean
        rollup:
          exists: true
          along: [child_of*, in_folder*]
          max_depth: 12
          condition:
            action: "entity.status ~= 'open'"
            project: "entity.status == 'on_hold' or entity.status == 'dropped'"
            folder: "entity.status == 'dropped'"
```

- `along:` lists relation segments. A segment with a `*` suffix repeats zero
  or more times; a segment without it is walked once. A repeated segment must
  lead from a type back to the same type, and must be declared to-one on the
  side it walks (`max_outgoing: 1`, or the matching cap for an inverse). An
  `along:` walks up a tree, not down.
- `max_depth` is required, from 1 to 32. It caps the number of hops and is
  part of the meaning: "ancestors within N hops". Every backend stops at the
  same depth.
- `condition:` maps a visited type to a predicate expression. `entity` is the
  visited entity, not the source. A type with no entry is walked through but
  never counts. At least one entry is required. A node condition reads the
  visited entity's stored properties, `now()` and `today()`, and the visited
  type's own roll-ups, one level deep (see roll-up over roll-up below). It
  cannot read a computed property, `current_user`, `has_role`, `related()` or
  a graph function. A property with a declared default reads as that default
  when the row omits it.
- `along:` cannot be combined with `via:`, `type:`, `where:`, `window:`,
  `pick:`, `climb:`, `when_parent:` or `siblings_before:`; the schema fails to
  load.
- The functions are `exists`, `min` and `max`. `min` and `max` need the same
  property type on every type with a condition entry. `count`, `sum`, `pick`
  and `all` are refused.

The source itself is never visited. An entity reached along several paths
counts once. A loop in the data ends at `max_depth`. A walk from one entity
that would hold more than 50,000 rows the reader may read, or read more than
50,001 edges in one hop, fails, and the roll-up then has no value for that
entity. A roll-up statement on PostgreSQL, and a roll-up call on SQLite,
also stops after 5 seconds. The timeout covers every entity in that
statement or call, so the roll-up then has no value for any of them. A list
or count whose filter the store answers fails with an error instead. In any
other list or count, the rows without a value do not match a condition on
the roll-up and are left out. A URL filter for an empty value
(`filter[<rollup>]=`) is the exception: it keeps those rows. See the
access guide for what these bounds reveal.

**Earlier siblings (`siblings_before:`).** A `siblings_before:` roll-up looks
at the siblings that come before the entity in a parent's manual order. Use
it for sequential work, such as "an earlier action in this sequential
project is still open".

```yaml
entities:
  action:
    properties:
      waiting:
        type: boolean
        rollup:
          exists: true
          siblings_before: child_of
          where: { status: open }
          when_parent: { ordering: sequential }
          climb: true
          max_depth: 12
```

- `siblings_before:` names a relation whose incoming side is orderable
  (`orderable: incoming` or `both`), that is declared to-one on the source
  side, and whose endpoint types are not content-scoped. Siblings are the
  other sources of that relation into the same parent.
- `where:` filters the siblings and `when_parent:` filters the parent. Both
  follow the `where:` rules, including the default rule, and each key must be
  a declared property of every sibling or parent type.
- The order is the edge's `_order_in` value, as in the SPA: numbered edges
  first, by number, then the rest; ties by source id.
- `climb: true` also judges every ancestor along the relation, within
  `max_depth` (1 to 32). The roll-up is then true when the entity or any
  ancestor has an earlier matching sibling.
- The functions are `exists` and `count` (how many matching siblings come
  first). `count` cannot be combined with `climb`.

An entity with no edge of the relation has no earlier sibling. A drag reorder
changes the value at once, because nothing is stored.

**Roll-up over roll-up.** A `via:` roll-up with a `condition:` judges each
related entity with a predicate expression, and that expression may read the
related type's own roll-ups. So may an `along:` node condition, for the
visited type's roll-ups. The project below has an available action when a
direct child passes four roll-ups of its own:

```yaml
entities:
  project:
    properties:
      has_available_action:
        type: boolean
        rollup:
          exists: true
          via: children
          condition:
            action: >-
              entity.status == 'open' and entity.held == false
              and entity.held_by_tag == false
              and entity.waiting == false
```

- `via:` names one relation; to walk it from the far side, use the
  relation's `inverse:` name (here `children` for `child_of`). `where:`,
  `type:` and `pick:` are not allowed with `condition:`. The functions are
  `exists`, `count`, `min` and `max`.
- Nesting is one level deep, for `via:` and `along:` alike. A roll-up read in
  the condition may not itself read a roll-up, and the schema fails to load
  on a longer chain or a cycle.
- The inner roll-up is computed for the reader, over what the reader may
  read, before the outer roll-up folds it.
- When a related or visited entity's inner value is absent for the reader,
  the outer value is absent for that source. It is never computed from a
  partial view.

**How a roll-up differs from a computed property.**

| | Computed | Roll-up |
| --- | --- | --- |
| Reads | The entity's own properties | Properties of related entities |
| When | On every write, then stored | On every read, never stored |
| Access | One value for every reader | Per reader: it counts only what the reader may read |
| Filter, sort, group | Yes, like any stored property | In a list, yes; on a board, no |
| Conditions and triggers | Yes | Only a list `condition:` and a roll-up `condition:`; elsewhere a condition that names one fails to load |

**Access.** A related entity the reader cannot read is never counted. A related
entity whose `where`, `latest_by`, `min`, `max` or `sum` property is hidden from
the reader by a `visible:` grant is left out, as if it did not match. When the
`pick` property of the latest entity is hidden, the roll-up has no value; rela
does not fall back to an older entity. On a path, every entity in between is
checked too: an entity the reader cannot read breaks the paths through it, so
a far entity reached only through it is not counted. An `along:` walk stops
at an entity the reader cannot read, so a hidden project also hides the
folders above it. A sibling or parent the reader cannot read does not exist
for `siblings_before:`, and a hidden ancestor ends a climb. A
`siblings_before:` roll-up is absent for every child of a parent when the
reader may not read `_order_in` on the edge of a sibling the reader can see.
Two readers can therefore see different values for the same entity.

**Where the value appears.** The entity API (`GET /api/v1/{type}/{id}`, and the
responses of create and update), the entity detail page, view sections, list
rows, dashboard cards, and the MCP `show_entity` tool. Each roll-up costs one
store query per page, whatever the page size; send `rollups=false` to leave
roll-ups out of a list response. A list can filter, sort and group on a
roll-up. rela then computes the roll-up for every row the list scopes before it
pages, so such a list is slower on a large type. A kanban board cannot filter
on a roll-up; an `app.yaml` that tries fails to load.

**List conditions.** A list `condition:` can read a roll-up, as in
`entity.held == false`. rela computes the roll-ups the condition reads for the
candidate rows, then judges the condition. On PostgreSQL an `exists`
`along:` or `siblings_before:` roll-up compared with `== true` or `== false`
is pushed into the list query when every node condition lowers to SQL and the
reader may see the roll-up on every row. Otherwise the condition runs in Go,
and its cost grows with the number of rows of the type, not with the page. A
condition with `now()` or a date comparison does not lower yet. A row whose
roll-up value is absent for the reader (over its row cap, or hidden) is left
out, whatever the condition does with the value, `not` included. A list
condition cannot read a `body_tasks` roll-up.

**Live refresh.** A list refreshes when an entity changes whose type a
roll-up the list reads reads, through a nested roll-up too. A list reads a
roll-up when a column, a sort, a filter, a filter control or its
`condition:` names it. The data-entry config sends this set as the list's
`refresh_types`, and only that list refetches, not every list of its type.
Pages, kanban boards and sidebar counts get no such refresh: they update on a
change to their own type only. A `records:` roll-up gets none either,
because a record write raises no change event.

**Writes.** Setting or unsetting a roll-up through the CLI, MCP, Lua or the
data-entry API is refused. A whole-entity update that sends back the value it
read is accepted; the value is not stored. A value already in the markdown
file under a roll-up name (written by hand) is replaced by the computed value
on the surfaces above; Lua scripts and search still see the stored value.

**Caching.** The entity's `ETag` covers its stored content, not its roll-ups. A
change to a related entity changes the roll-up without changing the `ETag`, so
a `GET` on a type with roll-ups never answers `304 Not Modified`. `If-Match`
keeps working.

### Rows

A `rows` property holds a short, ordered list of rows on the entity itself,
such as the ingredients of a recipe. Each row is an object with the declared
fields. Use it for lists that belong to one entity and are edited with it;
use a [record type](records.md) for data that grows without bound.

```yaml
entities:
  recipe:
    properties:
      title: { type: string }
      ingredients:
        type: rows
        rows:
          max: 50
          fields:
            item: { type: string, required: true }
            grams: { type: decimal, scale: 1 }
            unit: { type: enum, values: [g, ml, pcs] }
```

- `rows.max` is the most rows the value may hold, from 1 to 1000.
- `rows.fields` declares 1 to 50 fields. A field follows the record field
  rules: a scalar type or an enum, not a list, file, computed or roll-up. The
  field name `key` is reserved for the row key.
- A rows property takes only `label`, `description`, `required` and `rows`.
  It is only valid on entity types, not on relations.

A write is refused (`422`) when the value is not a list, holds more than
`max` rows, or has a row that is not an object, an unknown field, or a list
or object in a cell. A wrong cell value, such as an unknown enum value, is a
warning like any other property value, and names the row: `Row 2: unit: ...`.
A stored value that breaks the structure, such as a file edited by hand past
`max`, does not block an update or patch that leaves the rows unchanged:
that write succeeds with a warning. A write that changes the rows must fix
them. Other writes, such as a copy or a trigger output, still refuse the
value.

A finding about one row carries a JSON pointer to it in the error `source`
or warning `path`: `/properties/lines/1` for the second row, and
`/properties/lines/1/unit` for one of its cells. The index starts at 0.

#### Row keys and row operations

Each row can carry a `key`: 1 to 64 letters, digits, `-` or `_`, unique within
the value. A write that changes a rows value gives every row without a key a
new one, so a row keeps its key when other rows are added, moved or removed. A
value that a write leaves unchanged keeps its rows as stored. A bad or repeated
key is refused like any other structure error.

A `PATCH` can change single rows instead of sending the whole list. Name the
property under `rows` and give a list of operations, applied in order:

```json
{"rows": {"lines": [
  {"op": "insert", "values": {"item": "flour", "qty": 200}},
  {"op": "insert", "key": "eggs", "before": "r4k2...", "values": {"item": "egg"}},
  {"op": "update", "key": "eggs", "values": {"qty": 2, "unit": null}},
  {"op": "remove", "key": "r7m1..."}
]}}
```

- `insert` adds a row at the end, or before the row keyed `before`. `key` is
  optional.
- `update` changes the named cells of the row keyed `key`; `null` clears a
  cell. Other cells stay as they are.
- `remove` drops the row keyed `key`.
- `values` never names `key`. A property named under `rows` cannot also be
  set or unset in the same request.

The operations apply to the value stored when the write lands, so two people
who change different rows at the same time both keep their change. Two updates
of the same row keep the last value of each cell. An operation on a key that
no row has, for example one another writer just removed, is refused with
`422 invalid_row_op`; read the entity again and retry. Add `If-Match` to
refuse the write when anything changed since you read it. The result must
still pass every rule above, including `max`.

The same operations work outside HTTP:

- Lua: `rela.update_entity(id, nil, nil, {rows = {lines = {{op = "remove",
  key = "r7m1..."}}}})`. A Lua table cannot hold `nil`, so put
  `rela.sync.EMPTY` in `values` to clear a cell.
- MCP: the `update_entity` tool takes the same object as its `rows` argument.
- CLI: `rela update ID --rows '{"lines":[...]}'`, or `--rows-file` with a
  file or `-` for stdin.

Each refuses an unknown field in an operation, an empty list of operations
and an operation without `op`. An operation that cannot apply is an error,
and nothing is written.

The data-entry app edits rows as a table. Each cell uses the input of its
field type. You can add a row up to `max`, remove a row and move a row up or
down. A finding shows at its row. The form saves your changes as row
operations, so two people who edit different rows of one entity both keep
their change. If someone else removed a row you changed, the form drops that
change, saves the rest and tries once more. If that also fails, the table
shows the stored rows with a message, and you make your change again. Rows
cannot be filtered, sorted, grouped or searched, and cannot be set by an import map, a sync connector or
an LLM action. Lowering `max` or removing a field needs a data migration.

#### Reference fields (`refs`)

A row field can point to another entity. Declare the field as a `string` and
name a relation type for it in `rows.refs`:

```yaml
relations:
  uses:
    from: [recipe]
    to: [ingredient]

entities:
  recipe:
    properties:
      ingredients:
        type: rows
        rows:
          max: 50
          fields:
            item: { type: string }
            grams: { type: decimal, scale: 1 }
          refs:
            item: uses
```

A cell of a ref field holds the id of the entity it points to. For every
distinct id in the property, rela keeps one `uses` relation from the recipe
to that entity. Trace, `related(...)`, backlinks and roll-ups follow these
relations like any other.

- The relation must lead from the owner type to exactly one entity type. It
  must be a plain edge: not symmetric, owning, scoped (`within`), content
  scoped, orderable, and without an inverse or properties.
- Only one rows property may name a relation type. Several fields of that
  property may name the same one.
- When a write adds an id, the id must name an entity of the target type that
  you can read. A missing id and an id you cannot read give the same error.
  You also need permission to create the relation.
- A write that removes the last cell holding an id deletes its relation. A
  write that leaves a cell unchanged does not touch its relation, so you can
  still unlink or delete a referenced entity by hand. The cell then keeps the
  old id.
- The relations are written after the entity. If a relation write fails, the
  entity is saved and the failure is reported. Saving the cell again does not
  repair it, because the stored value already holds the id. Clear the cell,
  save, and fill it in again, or fix the relation by hand.
- A reader who cannot read one of the referenced entities sees the whole
  property as redacted. Search never shows a rows property with refs.
- You cannot change such a property while it holds an id of an entity you
  cannot read.
- A batch create cannot reference an entity created in the same batch.

### Integer ranges (`min` and `max`)

An `integer` property can declare the lowest and highest value it allows.
Both bounds are inclusive, and you can set one without the other:

```yaml
impact:
  type: integer
  label: Impact
  min: 1
  max: 5
```

A value outside the range is an invalid value:

- A write through the API, MCP or the CLI still succeeds, with a
  `property_value_invalid` warning that names the range. A hand-edited file
  can hold such a value too, so rela warns rather than refuses.
- `rela analyze properties` and `rela validate` report every stored value
  outside the range.
- The data-entry form sets `min` and `max` on the number input, so its
  stepper stays in range. It does not stop you saving a value outside it.
- `/api/v1/_schema` and the MCP `schema` tool carry `min` and `max` on the
  property.
- A dashboard matrix card over the property shows the whole range as its axis
  (see the data-entry guide).

The schema fails to load when `min` is above `max`, when `min` or `max` is set
on a type other than `integer` or `decimal`, or when it is set on a `list`
property. On a `file` property `max` keeps its own meaning, the attachment cap
below, and `min` is refused. The bounds are whole numbers, also on a `decimal`
property: `min: 0` works, `min: 0.5` does not load.

A range is a validation rule, not part of the data shape: adding or changing
one needs no data migration.

### Decimal numbers

A `decimal` property holds an exact decimal number, such as a price or a
number of hours. Use it where `integer` is too coarse and a rounding error is
not acceptable:

```yaml
price:
  type: decimal
  scale: 2      # at most two digits after the point
  min: 0
  display:
    currency: EUR
```

**Stored form.** rela stores a decimal as text in plain decimal notation: an
optional sign, digits, and optionally a point followed by digits, such as
`12.50`, `-3` or `0.125`. The text is kept exactly as written. rela does not
rewrite `12.50` to `12.5`, so a file you save is not changed by the next
write. In the markdown front matter the value is quoted:

```yaml
price: "12.50"
```

An unquoted number (`price: 12.5`) is accepted too. YAML reads it as a binary
number, so a trailing zero you typed is lost: rela reads the shortest decimal
text for that number, `12.5`. Quote a decimal to keep its exact text.
The same holds for a write through the API, MCP or a script: send a decimal
as a string. A number is stored as its shortest decimal text, so a value with
more than about 15 significant digits has already lost its last digits.
Exponents (`1e3`), a leading or trailing point (`.5`, `5.`), thousands
separators and values longer than 64 characters are not decimals; validation
reports them as invalid values.

**Comparing.** Every comparison is numeric and exact: `12.50` equals `12.5`,
and `9` sorts before `10`. This holds for `--filter`/`--where`, list filters
and sorting on every storage backend, conditions, and validation rules. rela
never converts a decimal to a binary floating-point number.

**`scale`.** The most digits allowed after the point, from 0 to 30. A value
with more digits is an invalid value, reported like an out-of-range value: a
write succeeds with a warning, and `rela analyze properties` lists it. rela
does not round a value to fit. The data-entry form steps the number input by
the smallest digit (`0.01` for `scale: 2`).

**Expressions.** In a computed property or a condition, a decimal supports
`+`, `-`, `*` and unary `-`, and every comparison. Division is not available,
because its result is not always a finite decimal. A decimal does not mix with
an integer or a number literal in arithmetic: `entity.price * entity.qty` needs
both to be decimals. A literal compared with a decimal is read as a decimal,
so `entity.price > 9.5` and `entity.price == '0.10'` both work. A computed
decimal is stored in its shortest form: `"12.50"` times `"3"` stores `"37.5"`.

**Not yet supported.** These are planned but not built:

- Roll-up `sum`, `min` and `max` over a decimal, and a roll-up `where:` on a
  decimal. `latest_by` with a decimal `pick` works.
- `unique: true`: `12.5` and `12.50` are the same number, and uniqueness
  compares stored text.
- Bounds with a fraction (`min: 0.5`).
- A dashboard matrix card axis over a decimal.

A decimal sorts and filters in rela itself rather than in the database, like
an integer, so a list over a decimal property is not served by a derived
index.

### File attachments and `max`

A `file` property holds an attachment. By default it holds **one** file
(`max` unset or `1`): uploading a new file replaces the existing one. Set
`max` above 1 to allow several files on the same property:

```yaml
supporting_docs:
  type: file
  max: 5 # up to 5 files on this property
```

With `max > 1` the property value is a **list** of attachment paths, the
data-entry UI shows a multi-file picker (add up to `max`, remove
individually), and uploading a file whose name already exists auto-suffixes
it (`report.pdf` → `report (1).pdf`). `max` must be `>= 1` and only applies
to `file` properties.

In a list column and a `display: table` view column, a `file` property shows
the file name with a paperclip, linked to the download, not the stored path.
Several files show as "N files", which opens to the list of linked names. A
long name is cut off with an ellipsis; hover it for the full name. A column
that links to the row (`link:`) and a card field show the names without
download links.

### Attachment security: scanning, allowlist & transforms

Uploaded attachments are inspected before they are stored. A native MIME
allowlist (sniffed, blocks SVG/HTML/executables) is always on; virus scanning
and byte transforms (metadata strip, resize, document disarm) are opt-in and
driven by **external commands you configure** — rela ships no scanner or image
library. Policy lives in a global `attachments:` block plus per-property
overrides:

```yaml
attachments:
  allow: default-safe # MIME allowlist preset (or a list)
  scan_cmd: [clamdscan, --no-summary, "{in}"] # configuring this enables scanning

entities:
  report:
    properties:
      evidence:
        type: file
        transform:
          - cmd: [exiftool, -all=, "{in}", -o, "{out}"] # strip metadata
```

Commands use array args (no shell — no injection) with `{in}`/`{out}`
placeholders rela substitutes with temp paths it owns; each runs under a
timeout and output-size cap. **Configuring a `scan_cmd` enables scanning**
(fail-closed: rejects on a hit **or** when the scanner can't run); a property
can opt out with `scan: off`. See the dedicated
[Attachment Security guide](attachment-security.md)
for the full configuration and vetted command recipes (ClamAV, vips, exiftool,
qpdf, ImageMagick).

### Date Formats

For `date` properties, specify the format using Go layout strings:

```yaml
properties:
  valid_until:
    type: date
    format: "2006-01-02" # YYYY-MM-DD (ISO 8601, default)
```

Common formats:

| Format   | Example      | Go Layout              |
| -------- | ------------ | ---------------------- |
| ISO 8601 | `2025-02-01` | `2006-01-02` (default) |
| European | `01/02/2025` | `02/01/2006`           |
| US       | `02/01/2025` | `01/02/2006`           |
| Long     | `1 Feb 2025` | `2 Jan 2006`           |

### Display formats

`display:` says how the web interface shows a property's value. It does not
change the stored value. There are two formats, `currency` and `link`, and a
property takes at most one.

#### Currency

```yaml
properties:
  value:
    type: integer
    display:
      currency: EUR
```

The value 3500 then shows as "€ 3.500,00" in a Dutch browser and
"€3,500.00" in an American one. An amount always shows the currency's minor
unit: two digits for EUR and USD, none for JPY. So amounts on one page line
up, whole or not. The format applies wherever the value is shown: kanban
cards and column summaries, list cells, and the entity page. Form inputs stay
plain numbers.

A decimal shows at least the currency's minor unit, and more when it was
written with more, so `12.5` shows as "€ 12,50" and `0.125` as "€ 0,125".
With `scale:` it always shows that many digits. The amount is formatted from
the stored text, not from a binary number, so it stays exact.

`currency` needs a single-valued `integer` or `decimal` property, and an
ISO 4217 code:
three upper-case letters, such as `EUR` or `USD`. Config load checks both. It
does not check the code against a list: the browser formats every
well-formed code, and shows a code it does not know as the code itself.

#### Link

```yaml
properties:
  pdf_url:
    type: string
    display:
      link: true
```

A string that holds a web address then shows as a link wherever the value
is shown: the entity page, view sections, list and table cells, kanban cards
and calendar entries. A web link opens in a new tab. Clicking the link opens
only the link, not the card or row it sits on.

Only a value that starts with `http:`, `https:` or `mailto:` becomes a link.
The check ignores upper and lower case and leading spaces. Any other value
shows as plain text, so a stored `javascript:` or `data:` value can never
become a link. A value without a scheme, such as `example.com`, also stays
text. A `mailto:` link drops anything after `?` or `#`, such as a `bcc=`, so
a click cannot add recipients the reader does not see.

By default the link text is the address itself. A long address stays on one
line and ends in `…`; hovering the link shows where it goes. To show a fixed
text instead, set `link_text`:

```yaml
properties:
  website:
    type: string
    display:
      link: true
      link_text: Website
```

Every value of `website` then shows as a link named "Website". Screen readers
read that name, and the link has no tooltip with the address. A value that
does not become a link shows as itself, not as the link text. When a list or
board column shows a property that several types declare, it uses the
`link_text` only if all those types set the same one; otherwise it shows the
address.

Forms show a text input with the URL keyboard on phones. The value is not
checked: a value that is not a web address still saves, and shows as text.

`link` needs a single-valued `string` property without `values:`, and
`link_text` needs `link: true` and may not be blank. Config load checks this.

#### Image

```yaml
properties:
  logo:
    type: file
    display:
      image: true
```

A `file` property marked `image: true` holds one image. The server refuses
anything else:

- The content must be a PNG, JPEG, GIF or WebP image. The server judges the
  bytes, not the file name or the type the browser reports, so a script
  renamed to `logo.png` is refused.
- SVG is refused, as are HTML and every other type. An SVG can carry script.
- The file may be at most 5 MiB. A larger upload gets a 413 answer.
- `accept:` may narrow the image types, for example `[image/png]`. It cannot
  add a type that is not an image.

The upload uses the same storage, permissions, scan and `transform:` steps as
any `file` property. These checks run on the upload before any `transform:`
step; a step is written by the operator and its output is not checked again.
An `image:` transform step re-encodes the upload and drops its metadata.

The image shows as follows:

- The form shows an upload control with a preview, and replace and remove
  actions. A create form stages the pick and uploads it after the entity is
  saved.
- The entity page shows the image as a preview.
- A list column for the property (`columns: [{property: logo}]`) shows a
  32 px thumbnail. The address of the image is built from the row's own value
  and id, so the list asks the server for nothing extra. The browser loads
  each image lazily, one request per visible row.

Downloads are served with `Content-Disposition: attachment`,
`X-Content-Type-Options: nosniff` and a sandboxing `Content-Security-Policy`,
as for every attachment.

`image` needs a `file` property that holds one file: no `list: true` and no
`max` above 1. It cannot be combined with `currency` or `link`. Config load
checks this.

`display` is a map so that more formats can join later, such as a
percentage or a unit.

### Datetime Properties

Use `datetime` for a **time-bearing instant** (a specific point in time, not
just a calendar day). Unlike `date`, a `datetime` value carries a time-of-day.

```yaml
properties:
  starts_at:
    type: datetime
    description: "When the event begins"
```

Semantics:

- **Stored as UTC RFC3339** (e.g. `2026-07-13T12:30:00Z`). Values written
  through the data-entry app are always normalized to a UTC instant.
- **Bare dates are accepted as midnight UTC.** A hand-edited value like
  `2026-07-13` on a `datetime` property is interpreted as
  `2026-07-13T00:00:00Z`. (Note that such a midnight-UTC value displays on the
  previous evening in time zones west of UTC — see the data-entry docs.)
- **Values may be quoted or unquoted** in YAML frontmatter. An unquoted
  timestamp is parsed as a timestamp; both round-trip correctly.
- **Filtering and sorting compare as instants** (down to the second).
  Equality (`=`) is therefore strict-instant: `starts_at=2026-07-13` (which
  parses as midnight) does **not** match `2026-07-13T12:30:00Z`. Use `>=` and
  `<` to query a day or range.
- **Mixed `date` + `datetime` columns sort chronologically** together.

The data-entry app renders `datetime` properties with a date+time picker and a
configurable display time zone — see the data-entry guide.

A calendar-feed source can use a `datetime` property (as its `date:` or
`end_date:`) to emit a **timed** event; a `date` property emits an all-day
event. Start and end must be the same kind (all-day or timed), and timed events
are rendered in UTC.

### Property Type Examples

```yaml
properties:
  # String - free-form text
  title:
    type: string
    required: true

  # Date with explicit format
  valid_until:
    type: date
    format: "2006-01-02"
    description: "When this evidence expires"

  # Integer
  risk_score:
    type: integer
    description: "Risk score from 1-10"

  # Boolean
  archived:
    type: boolean

  # Inline enum
  severity:
    type: enum
    values: [low, medium, high, critical]

  # Reference to custom type
  status:
    type: status
    required: true

  # File attachment
  screenshot:
    type: file
    description: "Screenshot of the issue"

  # Multi-select enum (list: true)
  tags:
    type: enum
    values: [frontend, backend, api, database, security]
    list: true # Allows selecting multiple values
```

## Relations

Relations define how entity types can be connected:

| Field          | Description                                     |
| -------------- | ----------------------------------------------- |
| `label`        | Display name                                    |
| `description`  | Explanation of the relation's meaning           |
| `from`         | Source entity types (list)                      |
| `to`           | Target entity types (list)                      |
| `inverse`      | Inverse relation definition (string or object)  |
| `symmetric`    | `true` if relation is bidirectional             |
| `min_outgoing` | Minimum outgoing relations per from-side entity |
| `max_outgoing` | Maximum outgoing relations per from-side entity; new edges over it are refused (see Concepts) |
| `min_incoming` | Minimum incoming relations per to-side entity   |
| `max_incoming` | Maximum incoming relations per to-side entity; new edges over it are refused (see Concepts) |
| `scope`        | `identity` (default) or `content` — what the relation attaches to under content states (see below) |
| `owning`       | `true` if the source owns the target, which is then shown as part of it (see below) |
| `within`       | A scope relation: targets must be owned by the target of that relation (see below) |
| `on_change`    | Required with `within`: `clear` or `reject`, what a change of the scope does to a stale edge |

`rela analyze cardinality` reports a broken `min_incoming` or `max_incoming`
bound from the to-side entity. When the relation declares an inverse id, the
finding uses it and names the relation that declares the bound, for example
`must have at least 1 'part-of' (inverse of 'contains') relation(s), has 0`.
Without an inverse id, or when the inverse id is the relation's own name, the
finding says `incoming`:
`must have at least 1 'contains' incoming relation(s), has 0`.
With `-o json`, `RelationType` is always the declaring relation and `Inverse`
holds the inverse id; over MCP the same fields are `relation` and `inverse`.

### Relation scope (`scope:`)

With content states (an entity holding several faces such as `draft` and
`published`), every relation type declares what its edges attach to:

```yaml
relations:
  owned-by:    { scope: identity }   # attaches to the entity; shared by all states
  references:  { scope: content }    # attaches to a specific state (its tail side)
```

- **`identity`** (the default): the edge belongs to the entity as a
  whole. Ownership, containment, and membership are identity facts — a
  draft does not get a different owner than its published face by
  accident. A project that never uses content states behaves identically
  with or without the declaration.
- **`content`**: the edge belongs to one state on its **source** side; a
  draft may reference different targets than the published face. Targets
  are always entity-level — a relation can never point *at* a specific
  state of its target.

Unknown values are a load error. The declaration is consumed by worlds, which
serve a face's own content-scoped edges and resolve each neighbour through the
same world, and by copy definitions, which may copy content-scoped edges but
never identity-scoped ones. See
[Content States and Worlds](#content-states-and-worlds).

### Example Relation

```yaml
relations:
  addresses:
    label: addresses
    description: A decision addresses a requirement
    from: [decision]
    to: [requirement]
    min_outgoing: 1 # Each decision must address at least one requirement
    inverse: addressedBy # Simple form - the ID is also the display label
```

### Inverse Relations

The `inverse` field can be specified in two forms:

**Simple form** (recommended for most cases):

```yaml
inverse: addressedBy # The ID doubles as the display label
```

Without an explicit `label`, the ID itself is displayed — `addressedBy` renders as
`addressedBy`. Labels are **authored, never derived**: rela does not convert an
identifier into prose, because any such conversion encodes an English orthographic
convention (word splitting, capitalization) that is wrong for most languages. Use the
expanded form below to control the display text.

**Expanded form** (recommended whenever the ID is not the text you want shown):

```yaml
inverse:
  id: addressedBy
  label: "is addressed by" # Custom label
```

The inverse ID is also the key under which incoming edges are grouped in the data-entry
API's `GET /api/v1/{plural}/{id}/relations` response, and it's what surfaces in the help
modal's "Incoming relations" section. See [data-entry.md → Reverse Relations](data-entry.md#reverse-incoming-relations)
for how form widgets and list columns opt into reverse direction with `direction: incoming`.

#### Inverse name uniqueness

Inverse names must be globally unique across the schema. Two failure modes
are rejected at load time:

- **`inverse_name_collision`** — two relations declare the same `inverse:` ID.
  rela cannot tell which canonical relation an inverse-keyed lookup refers to,
  so this is treated as a structural error. Example:

  ```yaml
  relations:
    blocks:
      inverse: blockedBy
    prevents:
      inverse: blockedBy # rejected: collides with `blocks`
  ```

- **`inverse_shadows_canonical`** — a relation declares `inverse: X` where `X`
  is also the name of a separate canonical relation. The schema author
  most likely didn't mean for `X` to refer to two different relation sets at
  once. Example:

  ```yaml
  relations:
    r1:
      inverse: r2
    r2: # rejected: shadows the inverse of `r1`
      from: [...]
      to: [...]
  ```

**Exception:** symmetric relations are allowed to be their own inverse:

```yaml
relations:
  related-to:
    symmetric: true
    inverse: related-to # OK — symmetric self-inverse
```

Use the symmetric form when the relation has no preferred direction (e.g. "is
related to" reads the same from either side).

### Cardinality Constraints

Use cardinality to enforce rules:

```yaml
relations:
  implements:
    label: implements
    from: [solution]
    to: [decision]
    min_outgoing: 1 # Every solution must implement at least one decision
    max_incoming: 1 # Each decision can only be implemented by one solution
```

Check violations with:

```bash
rela analyze cardinality
```

#### How the bounds are enforced

The maximums are also enforced on write. A write that would give an entity
more edges than `max_outgoing` or `max_incoming` allows is refused. This holds
for the CLI, MCP, Lua scripts, the API, the web UI, CalDAV, triggers and
copies. The API answers 422 `cardinality_exceeded` on an entity PATCH, on a
POST of one relation, and on a relation restore from history.

Only new edges are refused. Data that is already over a bound stays readable
and editable, for example from a hand-edited file or a bound added later.
`analyze cardinality` reports it.

Some bulk paths do not check the bounds: `rela import` without `--mapping`,
data migrations, and restoring a soft-deleted entity with its edges. Run
`analyze cardinality` after them.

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

### Symmetric Relations

For relations that work in both directions:

```yaml
relations:
  conflictsWith:
    label: conflicts with
    from: [requirement, decision]
    to: [requirement, decision]
    symmetric: true
```

### Owned Items (`owning:`)

An owning relation makes the target part of the source. A task's subtasks
are the typical case: each subtask is a full entity, with its own properties,
relations and access rules, but people see it on its task's page rather than
on a page of its own.

```yaml
relations:
  subtask:
    label: subtask
    from: [task]
    to: [task]
    owning: true
```

What `owning: true` changes:

- **Navigation.** Opening an owned entity opens its owner's page, scrolled to
  the entity. Search results and the command palette show "in" and the owner's
  title next to an owned hit, and link there.
- **Delete.** Deleting the owner with cascade deletes the entities it owns, in
  the same transaction. If the principal may not delete one of them, nothing
  is deleted. Soft delete and restore take the owned entities along too.
- **Write rules.** An entity has at most one owner, an owner cannot itself be
  owned, and an entity cannot own itself. A write that breaks one of these is
  refused. This covers relations a copy writes. It also covers a restore: if
  an owned entity was restored on its own and then given a new owner, a later
  restore of its old owner is refused.

Owned entities still appear everywhere else: in lists, kanbans, calendars and
search. Nothing hides them.

The loader refuses `owning: true` together with `symmetric: true`, with
`max_incoming` above 1, and on a type that declares faces.

Data written outside rela, such as hand edits or imports, can still break the
write rules. `rela analyze owning` reports those entities. The detail page
then shows such an entity on its own page, because it has no single owner to
show it under. Only owners the principal can read count, so an owner the
principal cannot see is never revealed.

### Scoped Relations (`within:`)

A scoped relation may only point to a target that the source's scope owns.
A to-do that is in a project may only sit under a heading of that same
project:

```yaml
relations:
  in_project:
    from: [todo]
    to: [project]
    max_outgoing: 1
  has_heading:
    from: [project]
    to: [heading]
    owning: true
  under_heading:
    from: [todo]
    to: [heading]
    within: in_project
    on_change: clear
```

`within:` names the scope relation. The owner of a target is the source of
the target's incoming owning edge. Only that one edge counts; rela does not
walk further up.

`on_change:` is required and has no default. It says what happens to an edge
that a change of the scope leaves pointing outside it:

- `clear` removes the stale edge in the same transaction. The removal is
  audited and versioned like any other. It runs no automations.
- `reject` refuses the write. The caller must first change or remove the
  scoped edge.

A new edge to a target outside the scope is always refused, whatever
`on_change` says. A refusal answers 422 and names the rule. Removing the
scope edge counts as a change, so `clear` removes the scoped edges and
`reject` refuses. Deleting an entity is not checked: its edges go with it.
A clear needs the same delete permission as removing the edge by hand.

The loader refuses a schema where:

- `on_change` is missing or not `clear` or `reject`;
- the scope relation is unknown, is itself scoped, or lacks `max_outgoing: 1`;
- the scope relation's `from` does not include every type of the scoped
  relation's `from`;
- a target type has no owning relation, or more than one, so it cannot
  resolve to an owner;
- the scoped relation is owning, symmetric or content-scoped;
- `within` forms a cycle. The message names the cycle.

In the data-entry form the picker offers only targets the selected scope
owns, before the form is saved. It is disabled while the scope is empty.
Changing the scope empties the scoped field under `clear` and flags it under
`reject`. The schema API serves `within`, `on_change` and `scope_owners`,
the owning relation of each target type.

### Ordered Relations (`orderable:`)

Some relations have an order that only a person can decide, such as the tasks
of a project or the steps of a procedure. Declare the side that holds the
order with `orderable:`:

```yaml
relations:
  contains:
    from: [project]
    to: [task]
    orderable: outgoing # a project orders its tasks
```

| Value      | The order belongs to                                |
| ---------- | --------------------------------------------------- |
| `outgoing` | the source: a project orders the tasks it contains  |
| `incoming` | the target: a task orders the projects that hold it |
| `both`     | each side keeps its own order                       |

rela stores the place of each edge in a managed relation property:
`_order_out` for the outgoing side and `_order_in` for the incoming side. A new
edge goes to the end. You do not write these values yourself. The data-entry
app moves an edge when a user drags a row, and the API takes a position (see
the [API reference](data-entry/api-reference.md#moving-an-edge-position)).
Edges without a value, such as edges made before the relation was orderable,
come after the ordered ones, by id.

A symmetric relation cannot be orderable, because it has no source or target
side to hold the order.

The data-entry app shows and edits relation order on both sides. See
[Rows in relation order](data-entry.md#rows-in-relation-order).

## Query Scopes

An entity type can declare **query scopes**: named boolean expressions that
decide which rows a screen shows. A list or kanban selects one by name, and a
scope called `default` applies to every screen of that type unless the view
names another. The expression language is the same one a trigger's
[`when:`](flows.md#trigger-conditions) uses.

```yaml
entities:
  taak:
    label: Task
    properties:
      status: { type: status_enum }
      toegewezen_aan: { type: string }
    query_scopes:
      default: "entity.status ~= 'gearchiveerd'"   # hide archived everywhere
      actief:  "entity.status ~= 'gereed'"
      mijn:    "is_current_user(entity.toegewezen_aan)"
      archief: "entity.status == 'gearchiveerd'"
```

Declaring the rule on the type rather than on each screen means the project has
a vocabulary: "active tasks" is a thing an operator can refer to, and the rule
behind it is written once. It also means rela needs no built-in idea of what
"archived" means — the operator declares an ordinary property and two scopes,
and a concept rela would otherwise have to carry through the store, the API,
the search index and every export path stays out of the product entirely.

| Name | Meaning |
| --- | --- |
| `default` | Applies to every list, kanban and sidebar `entities:` item of this type that names no scope. Optional; without it, screens are unfiltered. |
| `all` | **Implicit and always available.** Resolves to no predicate, so `query_scope: all` withdraws the `default`. Reserved — a type cannot declare a scope by this name. |
| anything else | Applies only where a view names it. |

Scope names must start with a letter and may contain letters, digits, and
single `-` or `_` separators between them.

### Query scopes are presentation, not access control

**A query scope never decides what a principal is allowed to see.** The ACL
read gate in `acl.yaml` runs first and independently; a scope narrows what is
already permitted, for presentation reasons. This matters because the two read
alike in YAML: a scope written as `mijn: "is_current_user(entity.owner)"` looks
like "only my rows are visible", but it is a display filter, and anyone who
can reach the API can ask for `query_scope: all`. To restrict what a role may
read, use `scope_grants:` — see
[ACL: Authorization Overview](acl-overview.md).

One consequence worth knowing about: a scope that reads a property some role
hides with `visible:` earns a startup warning naming the scope, the property
and the roles. It is a warning rather than a refusal precisely because the row
was already gated on its own terms — but the two declarations disagree about
the same property, and whichever you meant, you probably did not mean both.

### Query scopes and worlds are different operations

They look adjacent and neither replaces the other:

| | `worlds:` | `query_scopes:` |
| --- | --- | --- |
| operates on | faces (content states of one entity) | property values |
| semantics | rank the faces and pick one per entity | include or exclude the entity |
| row count | never changes it | reduces it |
| the question | which version of X do I show | is X here at all |

So "archived" cannot be a face: an archived task is not a variant of a live
task that you would rank against it, it is a task that should not appear. The
two compose — a world picks the face, a scope decides whether the row is in the
list at all.

### Identity in a scope

A scope may read `current_user`, which is what makes `mijn:` above work. Two
consequences follow:

- A scope that never mentions the identity is evaluated exactly as an ordinary
  expression, and works on a deployment with no authentication.
- A scope that **does** mention it requires a resolved principal. On an
  anonymous deployment such a screen fails with an error rather than rendering
  an empty page, because the honest answers are the right rows or a failure,
  never somebody else's rows. Putting one in `default` therefore makes every
  screen of that type identity-dependent, and earns a startup warning saying
  so.

### Filtering on related entities

A scope can filter on the entities at the other end of a relation with
`related(entity, path, constraints)`. It is true when at least one entity
reached by walking `path` from the row matches `constraints`.

```yaml
relations:
  implements:
    label: implements
    inverse: implementedBy
    from: [ticket]
    to: [feature]

entities:
  feature:
    query_scopes:
      # Features with at least one ticket in progress.
      busy: "related(entity, 'implementedBy', { status = 'in-progress' })"
      # Features with none.
      idle: "not related(entity, 'implementedBy', { status = 'in-progress' })"
```

The arguments are:

- `entity`, the row being filtered. No other subject is accepted.
- `path`, one relation name or a list of them, such as
  `{'implementedBy', 'assigned-to'}`. The canonical name walks the relation
  forwards, from its `from:` side to its `to:` side. The `inverse:` name walks
  it backwards. A chain may mix the two.
- `constraints`, an optional table. `type = 'ticket'` picks one type where the
  relation allows several. On the last relation of the path you may leave
  `type` out if no property is constrained. The condition then matches an
  entity of any of the relation's types. Each type is checked against the
  reader's access on its own. If one type cannot be checked, the condition
  fails with an error that names it; add `type` to leave it out. A condition
  in `acl.yaml` always needs `type`, so adding a type to a relation never
  widens a grant. `id = 'PERS-001'` matches the final entity by its
  id. Every other key compares a property of the final entity with a string,
  for equality. A boolean property compares with `true` or `false`, written
  without quotes. A value may also be `current_user.id`, as described under
  [Matching the current user](#matching-the-current-user).

A constraint whose value is the property's schema default also matches an
entity on which the property is unset or empty: missing, null, an empty
string or an empty list. The default is the property's `default:`, or else its
custom type's `initial:` or `default:`. With
`blocked: { type: boolean, default: false }` on `action`,
`related(entity, 'has', { blocked = false })` matches a project with an
action that never had `blocked` written. The negation narrows to match:
`not related(entity, 'has', { blocked = false })` no longer matches that
project.

An entity the reader may not see does not count. It neither makes a row match
`related(...)` nor stops a row matching `not related(...)`. The result can
therefore differ per reader, and it is never shared between readers.

The following limits apply:

- Only the default content state takes part. An edge from a named face, or an
  endpoint's named face, is ignored.
- A relation declared `symmetric: true` is refused, because it has no
  direction to walk.
- The constraint compares for equality with a non-empty string, with
  `current_user.id`, or, for a boolean property, with `true` or `false`. A
  boolean refuses a quoted string and `current_user.id`. Any other property
  must be string-shaped: a string, enum, date, datetime or declared custom
  type, and not a list. For an enum, the value must be one of its declared
  values, so `current_user.id` is refused on an enum.
- A property that some role cannot see unconditionally, through `visible:`, is
  refused at startup. Matching on it would reveal its value to readers who
  cannot see it. After a live reload of `schema.yaml` or `acl.yaml`, the same
  case is refused per request instead.
- A form condition refuses `related(...)` at load. Forms evaluate their
  conditions in the browser, which cannot read relations.

#### Matching the current user

When ownership is a relation rather than a property, compare the final
entity's id with `current_user.id`. With a relation `verantwoordelijk_voor`
from `persoon` to `taak`, whose inverse is `heeft_verantwoordelijke`, and
`user_entity_type: persoon` in `acl.yaml`, this scope lists the open tasks of
the signed-in user:

```yaml
entities:
  taak:
    query_scopes:
      mijn: "entity.status ~= 'gereed' and related(entity, 'heeft_verantwoordelijke', { id = current_user.id })"
```

`current_user.id` is the only variable a constraint may read. It may stand
for `id` or for a string-shaped property that is not an enum.

The scope reads the identity, so the rules under
[Identity in a scope](#identity-in-a-scope) apply. A request without a
resolved user fails; it never returns rows.

The user's own entity follows the same read rules as any other. If the
reader's role cannot read the user entity type, the walk reaches nothing:
`related(...)` matches no row, and `not related(...)` matches every row the
reader can see. Grant read access on the user entity type when a scope must
tell the user's rows apart.

An ACL `when:` in `acl.yaml` refuses `current_user.id` in `related(...)` at
load. A grant must not depend on a second derivation of who is calling. Use
`role_relations:` to grant access through a relation to the user.

To create such a relation to the user when an entity is created, such as a
note's author, use the trigger placeholder `{{current_user.id}}` in a `relate`
output. See [relate](flows.md#relate). Unlike the condition variable, it is
empty rather than the raw login when no user entity was resolved.

#### Where `related(...)` works

Every surface below checks the path and constraints when it loads. A surface
answers each traversal once per page or batch, not once per row. Which
entities count depends on the surface:

| Surface | Which entities count |
| --- | --- |
| `query_scopes:` | Those the reader may see |
| View (list) `condition:` and next-action `condition:` | Those the reader may see |
| Validation `when_condition:` / `then_condition:` in the web app and over MCP | Those the caller may see |
| MCP `list_entities` `filter` | Those the caller may see |
| Validation in `rela validate` and `rela analyze validations` | All |
| Trigger `on.when:` in `flows.yaml` | All |
| State-machine transition `when:` | All |
| ACL `when:` in `acl.yaml` | All |

The last four run with system trust, so a hidden entity still counts. An ACL
`when:` or a transition `when:` therefore reveals one bit about entities the
principal may not read: whether the grant applies, or whether the transition
is offered. Keep such conditions to facts you are willing to disclose that
way. A traversal in either that compares a property some role cannot see
through `visible:` earns a startup warning. In
a view or next-action condition the same traversal fails every request that
evaluates it.

A surface refuses rather than guesses when it cannot answer a traversal:

- A trigger's `when:`, a transition's `when:` and an ACL grant fail
  closed. The trigger does not fire, the transition is refused, and the
  grant does not apply.
- A validation rule reports a load error for the rule and checks no entity
  against it.
- A view or next-action condition fails the request.

Every surface answers an entity on a named face like any other: a condition
follows identity-scoped relations only, and those edges belong to the whole
entity, so every face gets the same answer. This covers `related(...)` only.
`has_relation` and `count_relations` count per face. On a row of a faced
entity they count the identity-scoped edges plus the content-scoped edges of
that row's face, never another face's. On a faceless entity they count all its
edges, as before. If the store cannot answer the count, the grant does not
apply and the transition is refused. An ACL `when:` denies a historical
version, such as one read from the history view.

**Upgrading.** A trigger or transition `when:` with `related(...)` used to
refuse a row on a named face: the trigger did not fire and the transition
was refused. Both now answer such a row as they answer the entity. Review
those conditions on faced types, in particular `not related(...)`.

**Upgrading.** `has_relation` and `count_relations` used to count the edges of
every face on each row of a faced entity. They now count only the row's own
face and the identity-scoped edges. Review such conditions on faced types. A
negated condition, such as `not has_relation(...)` or an upper bound on
`count_relations`, now passes on a face that lacks the content-scoped edge. An
identity-scoped link from a faced entity is judged on every face row, so it is
refused when the grant denies on any one face.

Some grants cannot be expressed in the traversal's store query. A request from
a principal with such a grant fails with HTTP 422 and the error code
`query_scope_unsupported`, naming the cause. The same scope still works for
other principals. The cases are:

- the policy declares `inherit_roles_through`, a role relation gives read on
  the type a hop lands on, and no global role of the principal covers that
  read;
- the first hop walks forwards and the principal reads the scope's own type
  only on named faces;
- the client ceiling hides a compared property.

On the PostgreSQL and SQLite backends each property constraint gets a derived
index on the final entity type, so the filter does not scan every row of that
type. This covers query scopes and view and next-action conditions. An `id`
constraint derives no index: the store looks the named entity up by its key.

A list page answers the whole scope in the store query when every part of it
is one of these, combined with `and`, `or` and `not` at any depth:

- `related(...)` or `not related(...)`;
- `==` or `~=` between a string-shaped property, as defined above, and a
  string;
- `<`, `<=`, `>` or `>=` between a string-shaped property that is not a date
  or datetime and a string;
- any of these comparisons between an integer property and an integer;
- `entity.x == current_user.id`, `is_current_user(entity.x)` or
  `has_current_user(entity.list)`.

A list `condition:` follows the same rule. For example, this list of tickets
without a project runs as one store query:

```yaml
lists:
  inbox:
    entity_type: ticket
    condition: "not related(entity, 'in_project')"
```

On PostgreSQL and SQLite, `not related(...)` is a `NOT EXISTS` subquery. It
applies the same read rules as `related(...)`, so an entity the reader may not
see does not stop a row matching. The page and its total then cost the same
at any list size.

Any other scope, for example one with an ordered comparison of a date, is still correct. It is
evaluated after the store read, and its cost grows with the number of rows of
the type. The same slower path applies when the rest of the request does not
suit the store, for example with free-text search, a relation filter by
title, or a sort on a property that is not string-shaped. A list `condition:` that reads
a property the reader cannot see on every row also takes the slower path.

### Which surfaces apply scopes

Scopes shape **screens**. They are deliberately absent everywhere that answers
"what is actually in the graph":

| Applies | Does not apply |
| --- | --- |
| Lists, kanbans, and list search in the web app | `rela list`, `rela export`, `rela validate` |
| The list API, where `?query_scope=` selects one | `rela analyze` and the MCP `analyze` tool |
| | MCP `list_entities`, Lua `rela.list_entities` |
| | Trace and orphan reports |

The split is not an oversight. If the cardinality check honoured a `default`
scope that hides archived rows, archiving an entity with a missing required
relation would silence the violation — and `rela validate` would report clean
over data it was never shown.

#### Load-time checks on query scopes

The loader refuses the whole schema, and reports every problem it finds, when a
query scope:

- has a name outside the grammar above, or is called `all` in any
  capitalization;
- has an empty expression;
- fails to compile, or reads a property the entity type does not declare — the
  error names the type, the scope and the expression;
- uses `related(...)` with a relation that does not exist, does not start from
  the type, or is symmetric, or compares a property that the final type does
  not declare or that is not string-shaped;
- uses `related(...)` on a property that some role in `acl.yaml` cannot see
  unconditionally.

A `query_scope:` in `app.yaml` naming a scope the type does not declare
is refused when that config loads, listing the names the type does declare. It
never falls back to unfiltered: the difference between a typo that shows
nothing and a typo that shows archived records to everyone is the whole point.

## Content States and Worlds

An entity type can declare **faces**: several content states of one entity,
such as `draft` and `published`, or `en` and `nl`. A **world** is a named rule
that picks one face per entity for a reader. A **copy** moves content from one
face to another under a permission guard. This section is the key reference
for all three declarations. The guide
[How To Publish Content with Faces and Worlds](content-states.md) walks through
a complete setup, and the
[Data Entry Web App guide](data-entry.md#worlds-in-the-web-app-and-api) covers
the HTTP API and the web app.

All three declarations are optional. A schema with no `faces:`, `worlds:`, or
`copies:` behaves exactly as it did before, and a project can mix types that
declare faces with types that do not.

### Declaring faces

```yaml
entities:
  policy:
    label: Policy              # every face is a named row: POL-1@draft, POL-1@published
    faces:
      draft:     { label: "Draft" }
      published: { label: "Published" }
  ticket:
    label: Ticket              # no faces: one state, present in every world
```

| Key | Meaning |
| --- | --- |
| `faces` | A map from face name to face definition. A type without it has exactly one state, and that state appears in every world. |
| `faces.<name>.label` | Display text for the web app. Falls back to the face name. It has no effect on resolution. |
| `faces.<name>.messages.read_only` | The sentence the web app shows on a page or form that reached this face while the reader may not write it. Placeholders `{face}` (this face's label), `{world}`, `{title}` (the entity's display title). Undeclared shows nothing. |
| `faces.<name>.messages.notice` | The sentence the web app shows on a detail page that reached this face, whatever the reader may do with it — "this is a draft and not yet in force". Same placeholders. Undeclared shows nothing. |

The two message keys differ in who the sentence is about, and that decides
which one you want. `read_only` is about the **reader**: it appears only when
they may not write the face, so it explains a missing Edit button. `notice` is
about the **document**: it appears whatever they may do, because a draft is not
in force even for the editor rewriting it. A face that is writable by
definition can never show a `read_only`, which is why marking a draft needs the
second key. Both may be declared on one face; the page shows `notice` first.

```yaml
faces:
  concept:
    label: Concept
    messages:
      notice: 'Let op: dit is een concept en nog niet vastgesteld.'
  vastgesteld:
    label: Vastgesteld
    # nothing declared: this face renders no note
```

A face's declared name is also the coordinate its row is stored at, so the same
spelling works in a URL, in an `acl.yaml` grant, and in a `copies:` address. A
type declaring `faces:` stores nothing under the bare entity id: `POL-1` names
no row, only `POL-1@draft` and `POL-1@published` do. A type declaring no faces
is the opposite — it has one unnamed state stored under the bare id, and is
unaffected by any of this.

Adding `faces:` to a type that already holds data is therefore a migration, not
a relabelling: the existing rows sit at a coordinate that names no declared
face. See [Data Migration](data-migration.md).

A face name is a run of lowercase letters and digits, with further runs joined
by single hyphens: `draft`, `published`, `in-review`. Uppercase letters,
underscores, a leading digit, doubled hyphens, and `+` are rejected when the
schema loads. World names use the same grammar, because both reach URLs and
`acl.yaml` grants.

### Declaring worlds

```yaml
worlds:
  published:
    select: published
    overrides:
      guide: [en]                 # guides have no published face; English is it
    otherwise: exclude
    banner: "Published — this is what readers see"
  editorial:
    select: [draft, published]    # first existing face wins
    otherwise: default
  site-nl:
    select: [nl, en]
    otherwise: default
```

| Key | Meaning |
| --- | --- |
| `select` | The face to show, or an ordered list. The first face the entity has wins. A single name and a one-element list mean the same thing. |
| `overrides` | A map from entity type to a chain that replaces `select` for that type. It replaces the chain rather than extending it. |
| `otherwise` | **Required.** What happens to an entity whose type declares faces but that has none the chain names: `exclude` leaves it out of the world, `default` shows its unnamed state — which a faced type does not have, so `default` excludes it too. |
| `banner` | Optional text the web app shows on every page in this world. Empty shows no announcement. |
| `messages` | Optional. The web app's wording for what this world changes on a screen: `absent` (a detail page for an entity with no face here; placeholders `{face}`, `{world}`, `{title}`), `projection` (a list or board note on a faced type; `{world}` only, since a list has no single entity), `stand_in` (the badge on a row served a stand-in; `{face}`, `{world}`). A placeholder a surface cannot fill is left as written. The app has no default sentence; an undeclared entry shows nothing. |
| `on_absent` | Optional. `redirect: <world>` sends a reader who opens an entity with no face in this world to that declared world instead of showing the page. |
| `primary_for` | Optional. The faces this world is the canonical home of. Needed only when two worlds lead with the same face for a type. See below. |
| `label` | Optional. The world's name as the web app shows it: in the world switcher and for `{world}` in `messages`. The key stays the address (`?world=`). Absent or blank shows the key. |
| `hidden` | Optional, `true` or `false`. A hidden world is left out of the web app's world switcher, but `?world=` and the API still select it. Use it for a world that feeds another system rather than one a reader picks. It is presentation only, not a read boundary. The default world cannot be hidden: the load fails, because a URL without `?world=` lands there. |
| `edits` | Accepted and validated as a declared face name. Not used yet. |

A world resolves each entity to **at most one** face, using three rules in
order:

1. The type declares no faces, so the entity appears with its only state.
2. The entity has a face the chain names, so the first such face in chain
   order is shown.
3. Otherwise, `otherwise:` decides: `exclude` or `default`.

Rule 2 is why publishing works. If `POL-1` has no `published` face, it does not
exist in the `published` world. Absence is the publication bit.

Rule 3's `default` substitutes an entity's single unnamed state. A type
declaring `faces:` has no such state, so for those types `default` has nothing
to substitute and behaves as `exclude`. Write chains that name a face every
entity of the type can be expected to have.

`otherwise:` has no default, and a world without it does not load. The two
values are opposites and both are reasonable: a public world wants `exclude`,
an internal one usually wants `default`. Guessing wrong would mean a
`published` world quietly serving a draft, so the schema has to say which one
it means.

A schema that declares **no** worlds gets one generated world, named
`default`. It holds every entity once: a faceless type at its only state, a
faced type at the first face it has, in the order the type declares its faces.
A schema that declares worlds has only those worlds. There is no `default`
world beside them, and naming one anywhere in the configuration is a load
error (see [Load-time checks on worlds](#load-time-checks-on-worlds)). The
name `default` is reserved, so no declared world can take it.

Reading a declared world requires a `world:<name>` grant in `acl.yaml`; see
the
[ACL: Authorization Overview](acl-overview.md#scoping-a-grant-to-a-content-state).

#### Load-time checks on worlds

The loader refuses the whole schema, and reports every problem it finds, when
a world:

- declares neither `select:` nor `overrides:`, which would resolve every faced
  entity through `otherwise:` alone;
- omits `otherwise:`, or gives it a value other than `exclude` or `default`;
- names a face in `select:` that no entity type declares;
- names, in `overrides:`, an unknown type, a type that declares no faces, an
  empty chain, or a face that type does not declare;
- names a face in `edits:` or `primary_for:` that it does not qualify for;
- sets `on_absent.redirect` to a world that is not declared, or to a chain
  of redirects that returns to a world it has visited (itself included);
- sets `hidden: true` while it is the default world;
- is called `default` in any capitalization, or has a name outside the face
  grammar.

Beside declared worlds, every place that names a world refuses `default`,
because no world has that name: `on_absent.redirect`, a copy's
`landing.world`, `default_world:`, and in `app.yaml` a list's
`create_world`, a next action's `source_world` and `visible_worlds`, and
`app.default_world`. The configuration is used as written, so `default` is
never quietly read as some other world. In `acl.yaml`, a `world:default` grant
or a `default` entry in `worlds`/`deny_worlds` loads but matches nothing, and
`rela acl audit` reports it as B10.

#### The `default_world` key

A top-level `default_world:` key beside `worlds:` names the world a request
uses when it names none:

```yaml
default_world: published
```

It must name a declared world, or `default` when the schema declares no worlds.
Anything else, a different capitalization included, fails the load. The key
may appear only in the root schema file, not in an included one.

The key is required when more than one world is declared; a schema that
declares two or more worlds without it fails to load. A default taken from the
order of `worlds:` would change whenever someone sorted the block. With one
declared world the key may be left out and that world is the default. With
none, the default is the generated `default` world.

Lua scripts, the MCP server, the CLI, scheduled tasks, validation and the
documentation builder all read in this world. A scheduled task reads under its
principal's grants, so a bare id resolves to the first face in the default
world that the principal may read.

The data-entry web app lands a request without `?world=` in the world this key
names. `app.default_world` in `app.yaml` is a deprecated alias: it must
name the same world as this key (or as the only declared world when this key
is unset), and otherwise the configuration does not load. It does not satisfy
the requirement above; a schema with several worlds needs the key itself (see
[Data entry](data-entry.md#browsing-default-appdefault_world)).

### `primary_for:` — only when two worlds lead the same face

A face switcher in the web app ("go to the Dutch version") has to name a
**world**, because `?world=` is how a face is read and a face name is not a
world. Which world serves a face is normally inferred: it is the world whose
chain **leads** with that face. `site-nl` selecting `[nl, en]` is the world
that serves `nl`. It is not the world that serves `en`, which it only falls
back to.

That inference is unambiguous until two worlds lead the same face for the same
type. Then it is a genuine tie, and `primary_for:` breaks it:

```yaml
worlds:
  site-nl:
    select: [nl, en]
    otherwise: default
    primary_for: nl        # the canonical home of the Dutch face
  editorial-nl:
    select: [nl]
    otherwise: default
```

Two rules are enforced at load:

- **An undeclared tie is an error.** If several worlds lead a face for a type
  and none claims it, the schema does not load. Picking one would depend on the
  order the configuration happened to serialize in.
- **A claim may only confirm, never contradict.** Naming a face this world does
  not lead is an error, because the resulting control would navigate to a world
  where the face is not primary.

Sharing a chain head **is** the tie, whatever the worlds' `otherwise:` says. A
published world where absence means "not published", beside a lenient sibling
that substitutes instead, still needs one of them to claim the face: a reader
asking to be taken to a face they **have** is served the same row by both, so
`otherwise:` — which decides what happens to entities *lacking* the face —
cannot say which world the switch means.

The result is that every (type, face) some world leads resolves to exactly one
world, or the schema does not load. Anything naming the world that serves a
face can rely on getting an answer.

The key sits on the **world**, not on the face, because `overrides:` makes the
answer per type and face: one world can lead `en` for `guide` while another
leads it for `policy`.

### Relation scope under faces

Every relation type declares whether its edges belong to the entity or to one
face, with the `scope:` key described under [Relations](#relation-scope-scope).
When a reader in a world looks at an entity's relations, the edges are those
of the face being served, and each neighbour is resolved through the same
world on its own.

### Declaring copies

An ordinary write addresses one face by name and changes that face alone.
Moving content BETWEEN faces is a different operation: it happens only through
a **copy definition** that names the target face and carries its own permission
guard, which is what makes publishing an authorized operation rather than a
field edit.

```yaml
copies:
  publish:
    from: policy@draft
    to: policy@published
    label: Publish
    fields: all
    relations:
      implements: replace
    guard:
      permission: publish-policy
```

| Key | Meaning |
| --- | --- |
| `from` | The source face, as `type` or `type@face`. |
| `to` | The target face. When it names a face, `guard:` is mandatory. |
| `label` | Display text for the action in the web app. Plain text, no interpolation. Falls back to the definition name. |
| `on_success.message` | The confirmation the web app shows after the copy. Placeholders as for world messages; `{face}` is the face written. Falls back to the label. |
| `on_success.landing` | Where the web app goes afterwards: `written` (the face written, the default), `stay` (reload in place), `{world: <name>}` or `{face: <name>}`. |
| `fields` | `all` to copy every declared property, or a map from target property to source expression using the `{{...}}` interpolation grammar. A copy between different types requires an explicit map. |
| `keep` | With `fields: all`, a list of target properties the copy never writes: each keeps the target face's value, or stays unset on a new face. |
| `set` | With `fields: all`, a map from target property to a value the copy writes in place of the source's, using the same grammar as a `fields` map: literal text, `{{today}}`, `{{now}}`, `{{entity.id}}` and `{{new.<property>}}` of the source face. For example, `adopted_on: "{{today}}"` stamps the date of the copy. |
| `relations` | A map from relation type to `merge` (add the edges the target lacks) or `replace` (swap the target face's edges of that type). Only `scope: content` relation types can be listed. An omitted type is not copied. |
| `guard.permission` | The ACL permission a caller must hold on the source entity. **Required** whenever `to` names a face. |

A request invokes a definition by name and never supplies a mapping. See
[Invoking a copy](data-entry.md#invoking-a-copy) for the HTTP surface.

#### Load-time checks on copies

The loader refuses a copy definition that:

- targets a face without a `guard.permission`, because an unguarded
  definition would open the face to anyone who can name the copy;
- names a face or type that the schema does not declare;
- copies no fields, or declares both `fields: all` and a field map;
- declares `keep:` without `fields: all`, or keeps a property the target
  type does not declare;
- declares `set:` without `fields: all`, or sets a property the target type
  does not declare, a property under `keep:`, a file property, an external
  ref, or a computed, rollup or sequence property;
- uses `fields: all` on a copy into a different entity. That copy reads
  through the caller's visibility, so copying every field would write a
  redacted entity;
- lists an identity-scoped relation type, because such an edge is shared by
  every face and copying it could duplicate an edge that confers roles;
- sets `guard.when`, which is not implemented yet. A condition that is written
  but never evaluated is refused rather than ignored;
- sets `on_success.landing` to anything but `written`, `stay`, a declared
  world, or a face the target type declares — or to both a world and a face,
  to an empty mapping, or to a mapping with a key other than `world` or `face`.

A copy runs as one store transaction and is audited after it commits. The
PostgreSQL backend rolls back a failed copy. On the filesystem and in-memory
backends the transaction is a write lock only, so a failure part-way through
can leave a partially written target face.

### Declaring entity conversions

`conversions:` declares administrator-approved entity type changes. A user
invokes only a conversion name; the client cannot submit its own mapping.
Each destination property is mapped explicitly from the source entity with
the `{{source.property}}` interpolation syntax. `source` means the entity
being converted; it is the input to the mapping. For example,
`{{source.title}}` reads the old note's title and writes it to the task's
`title`. `{{new.title}}` is also accepted for compatibility with copy
definitions, but `source` names the conversion input more clearly. Unmapped
source properties are not carried forward. Every relation type incident to
the source must be mapped to a destination relation type or explicitly
dropped. Because `drop` is the keyword for a dropped relation, a schema that
declares conversions cannot also declare a relation type named `drop`.

```yaml
conversions:
  note-to-task:
    from: note
    to: task
    label: Convert to task
    fields:
      title: "{{source.title}}"
      description: "{{source.body}}"
    relations:
      related-to: related-to
      mentions: drop
```

When both types are faceless, their implicit, unnamed rows map to each other
and `faces:` can be omitted. This row is stored under the bare entity ID. It is
not a wildcard or a missing mapping. A type that declares `faces:` has only
named rows such as `POL-1@draft`; it has no empty-name face. If either type has
faces, declare a mapping for every source face. Use `""` as the source or
target name when mapping the implicit face.

Required destination fields not produced by the mapping are entered in the
conversion form. Before saving, Rela previews required fields and the effects
of relation mappings. The user confirms any configured relation drops.

A faced conversion names its face coordinates explicitly. For example, the
operator maps both policy faces to the target type and gives users a choice
when converting a draft:

```yaml
entities:
  policy:
    label: Policy
    faces:
      draft: {label: Draft}
      published: {label: Published}
    properties: {title: {type: string}}
  controlled-document:
    label: Controlled document
    faces:
      working: {label: Working}
      approved: {label: Approved}
    properties: {title: {type: string}}
conversions:
  policy-to-controlled-document:
    from: policy
    to: controlled-document
    fields:
      title: "{{source.title}}"
    faces:
      draft: [working, approved]
      published: [approved]
```

The user chooses `working` or `approved` for a draft source. The published
face maps directly to `approved`, since it has one configured choice. The
conversion moves the family rows, face-scoped relations, comments and history
lineage to the selected target faces; old entity links still resolve through
the alias.

The ACL role's `convert:` grant is separate from `rename:` and is matched
against the source type. Conversion rekeys the entity family and reuses rename
aliases and history lineage, so old entity links continue to resolve. See
[Converting an entity](data-entry.md#converting-an-entity) for the form and
preview behavior.

A conversion has these limits and effects:

- **Read access.** The caller must be able to read every face of the entity
  and every source field the mapping uses. A redacted field or a hidden face
  refuses the conversion instead of copying a value the caller cannot see.
- **Dropped relations.** Removing a relation needs the same `delete:` grant on
  the source type and face that deleting the relation needs. A relation the
  caller cannot see is still dropped or remapped, but it is never named in the
  preview or the error. Each removed or created relation gets an audit record.
- **Validation first.** Field validation, `unique:` properties and relation
  cardinality are checked before the first write.
- **No target triggers.** Triggers on the destination type do not fire
  for a conversion. The conversion writes exactly the mapped values.
- **Atomicity.** On postgres and SQLite the conversion is one transaction, and
  a failure rolls everything back. The filesystem and memory stores cannot roll
  back. If a later step fails after the rename, the rename, its audit record
  and the aliases are still recorded, so the log matches what was stored.

### Declaring task-item conversions

`task_item_conversions:` declares recipes that turn a task item in an entity's
body into a new, linked entity. A task item is a line such as
`- [ ] Write the migration`. In the body editor, each task item gets a button
that runs the recipe, like "Convert to issue" on GitHub. A type can have no
recipes, one, or several; with several, the user picks one.

```yaml
task_item_conversions:
  subtask:
    from: ticket
    to: task
    label: Convert to task
    item: remove
    relation: {type: has-subtask, as: to}
    fields:
      title: "{{item.text}}"
      project: "{{source.project}}"
```

| Key | Meaning |
| --- | --- |
| `from` | The type whose body holds the task item. |
| `to` | The type of the new entity. |
| `label` | The button and menu text. Required. |
| `relation.type` | The relation that links the two entities. |
| `relation.as` | The end the new entity takes: `to` makes the source the relation's `from`; `from` makes the new entity the `from`. |
| `face` | The face to create the new entity at. Required when `to` declares faces, and refused when it does not. |
| `item` | What the editor does with the item afterwards. `link` (the default) replaces the item's plain text with a reference to the new entity; links, references and images on the line stay after it. `remove` deletes the item and moves its nested items up one level. |
| `fields` | The new entity's properties. At least one is required. |

A field value is literal text with two kinds of placeholder:

- `{{item.text}}` is the text of the item's own line, without the checkbox and
  without nested items. References in the line become their IDs, and runs of
  whitespace become one space.
- `{{source.<property>}}` is a property of the source entity.

Any other `{{...}}` is a load error. The item text fills its placeholders after
the source values and is never read for placeholders itself, so
`{{source.secret}}` typed into a task item stays literal text.

A required property of `to` that the recipe does not map is asked for in a
dialog before the entity is created. The request may not set a property the
recipe maps.

`item: remove` keeps the item when removing it would lose something the new
entity does not hold: a second paragraph or a code block in the item, or a
link, image or other inline content on its line. The editor then links the
item instead. References on the line do not count, because they become IDs in
the item text.

A recipe is refused when the schema loads if the conversion could never
create its entity:

- `to` uses `id_type: manual`. The conversion has no ID to give it.
- `to` has a required `file` or `external_ref` property. Neither can come from
  a template or the required-fields dialog. A `file` property cannot be mapped
  either.
- A field's value cannot have the property's type. A lone
  `{{source.<property>}}` copies the stored value as it is. Any other template
  makes text, which fits a string or `rrule` property, or an enum when it is
  plain text naming one of the enum's values. Text never fills a list, a
  number, a boolean or a date.
- No field uses `{{item.text}}`, so the item's text would be lost.

A task-item conversion has these checks and effects:

- **Permissions.** The caller needs every right that creating the entity and
  the relation by hand needs: `create` on `to`, the relation's `create`, and any
  relation `when:` rule. The caller also needs `update` on the source, because
  the conversion is offered as an edit of its body. A source the caller cannot
  read answers as not found.
- **Read access.** Every `{{source.<property>}}` must be readable by the caller.
  A property the caller may not read refuses the conversion, whether or not it
  holds a value, rather than copying a value the caller cannot see. Fields filled from the item text pass the field write
  gate like any typed value.
- **Item text.** The text must be non-empty, at most 1000 characters and valid
  UTF-8, with no line breaks, control characters or text-direction controls.
- **Validation first.** Field validation, `unique:` properties and relation
  cardinality are checked before the first write. On every backend, a failed
  check leaves nothing behind.
- **Triggers fire.** Unlike a type conversion, this is an ordinary create,
  so the target type's `created` triggers fire.
- **The body is the editor's job.** The server creates the entity and the
  relation in one request and does not change the source body. The editor
  rewrites the item, and the body saves like any other edit. If the item
  changed while the request ran, the editor leaves it as it is and reports the
  new entity's ID.
- **Create forms.** The button appears only when the entity already exists,
  because the relation needs a source.

Checking a task item's box does not change the new entity's status, and the
box does not follow the entity.

### Checking stored states

`rela analyze states` reports state rows the schema does not account for. Three
kinds, each with its own remedy:

| Finding | Meaning |
| --- | --- |
| `undeclared-face` | A row under a face name no type declares, for example after a `faces:` entry was renamed or removed. |
| `bare-row-on-faced-type` | A row at the bare id on a type that declares `faces:`. No world's chain names the bare id, so nothing reaches the row. |
| `unknown-entity-type` | A row whose entity type the schema does not define at all. |

A face is checked against **its own entity type**: a `draft` row on a type that
declares no faces is reported even if another type declares `draft`. Each
finding names the thing you act on — the face for the first, the entity type for
the other two — because the remedy is per-type for those.

This is detection only. To move rows between faces, use the `rename_face` step
of the [data migration system](data-migration.md#renaming-a-content-state); to
adopt bare rows into a face, use `migrate_face`.

## Default Schema

When you run `rela init`, this default schema is created:

```yaml
version: "1.0"
iri: "https://example.org/ontology/architecture#"

types:
  status:
    values: [draft, proposed, accepted, deprecated, rejected, retired]
    default: draft

  priority:
    values: [critical, high, medium, low]

entities:
  requirement:
    label: Requirement
    aliases: [req]
    id_prefix: REQ-
    properties:
      title:
        type: string
        required: true
      description:
        type: string
      status:
        type: status
        required: true
      priority:
        type: priority

  decision:
    label: Decision
    aliases: [dec, adr]
    id_prefixes: ["DEC-", "ADR-"]
    properties:
      title:
        type: string
        required: true
      rationale:
        type: string
      status:
        type: status
        required: true

  solution:
    label: Solution
    aliases: [sol]
    id_prefix: SOL-
    properties:
      title:
        type: string
        required: true
      description:
        type: string
      status:
        type: status

  component:
    label: Component
    aliases: [comp]
    id_prefixes: ["COMP-", "AC-", "TC-"]
    properties:
      title:
        type: string
        required: true

relations:
  addresses:
    label: addresses
    description: A decision addresses a requirement
    from: [decision]
    to: [requirement]
    inverse: addressedBy

  implements:
    label: implements
    description: A solution implements a decision
    from: [solution]
    to: [decision]
    inverse: implementedBy

  realizes:
    label: realizes
    description: A component realizes a solution
    from: [component]
    to: [solution]
    inverse: realizedBy

  dependsOn:
    label: depends on
    from: [component, solution, decision]
    to: [component, solution, decision]
    inverse: dependencyOf
```

## Customization Examples

### Adding a Risk Entity Type

```yaml
entities:
  risk:
    label: Risk
    id_prefix: RISK-
    properties:
      title:
        type: string
        required: true
      likelihood:
        type: enum
        values: [low, medium, high, critical]
      impact:
        type: enum
        values: [low, medium, high, critical]

relations:
  mitigates:
    label: mitigates
    from: [decision, solution]
    to: [risk]
    inverse: mitigatedBy
```

### Adding a Stakeholder Type

```yaml
entities:
  stakeholder:
    label: Stakeholder
    aliases: [stk]
    id_prefix: STK-
    properties:
      name:
        type: string
        required: true
      role:
        type: string

relations:
  ownedBy:
    label: owned by
    from: [requirement, decision, component]
    to: [stakeholder]
    inverse: owns
```

### Multiple ID Patterns

Support different ID conventions in the same project:

```yaml
entities:
  requirement:
    label: Requirement
    aliases: [req]
    id_prefixes: ["REQ-", "FR-", "NFR-"] # Functional and non-functional
```

## After Modifying the Schema

rela reads `schema.yaml` on every run, so there is no rebuild step. After
editing it, check the result:

```bash
rela schema     # show the loaded schema
rela validate   # check the project configuration files
```

Note: Existing entities remain valid. The schema only affects creation and validation of new entities and relations.

**Schema evolution:** additive changes (new types, new optional properties,
new enum values) are adopted automatically. Changes that leave stored data
mismatched — a renamed property, a changed property type, remapped enum
values — are detected at startup and handled by the data-migration system:
`rela migrate status` shows where the data stands, `rela migrate gen` drafts
a migration, `rela migrate data` runs it. See the
[data-migration guide](data-migration.md).

## Filtering Entities

Filter entities by property values using the `--where` flag:

```bash
# Exact match
rela list control --where "status=accepted"

# Glob pattern (strings only, use * for wildcard)
rela list control --where "iso27001=A.9.*"

# Regex match (strings only)
rela list control --where "title=~access.*policy"

# Date comparison
rela list evidence --where "valid_until<2025-02-01"
rela list evidence --where "valid_until>=2025-01-01"

# Integer comparison
rela list risk --where "risk_score>=5"
rela list risk --where "risk_score<10"

# Boolean filter
rela list evidence --where "archived=false"

# Multiple filters (AND logic)
rela list control --where "status=implemented" --where "applicability=applicable"
```

### Filter Operators

| Operator | Description                 | Supported Types   |
| -------- | --------------------------- | ----------------- |
| `=`      | Equal (exact match or glob) | All types         |
| `!=`     | Not equal                   | All types         |
| `<`      | Less than                   | `date`, `datetime`, `integer` |
| `<=`     | Less than or equal          | `date`, `datetime`, `integer` |
| `>`      | Greater than                | `date`, `datetime`, `integer` |
| `>=`     | Greater than or equal       | `date`, `datetime`, `integer` |
| `=~`     | Regex match                 | `string`, `enum`, `<custom>` |

On a list property, each element is compared by the property's type. `!=`
matches when no element equals the value; the other operators match when any
element does. An empty list matches `=` without a value only. Wildcards and `=~`
work on lists of strings and enum values, not on lists of numbers, dates or
booleans.

`=~` matches any part of the value and is case-sensitive: `niveau=~hoog`
also matches `zeer_hoog`. Anchor the pattern (`^hoog$`) for a whole value. On
an enum, a pattern is not checked against the allowed values, so a misspelled
pattern matches nothing instead of reporting an error.

### Error Handling

Invalid filters produce helpful error messages:

```bash
# Unknown property
rela list control --where "typo=value"
# Error: unknown property "typo" for entity type "control"

# Invalid enum value
rela list control --where "status=invalid"
# Error: invalid value "invalid" (allowed: draft, proposed, accepted, ...)

# Invalid date format
rela list evidence --where "valid_until=not-a-date"
# Error: invalid date "not-a-date" for property "valid_until" (expected format: 2006-01-02)

# Invalid operator for type
rela list control --where "status>draft"
# Error: operator ">" not supported for enum property
```

## Sorting Entities

Sort entities by property values using the `--sort` flag:

```bash
# Sort by property (ascending)
rela list control --sort iso27001

# Sort descending
rela list evidence --sort valid_until --desc

# Sort by ID (default)
rela list control --sort id
```

Sorting is type-aware:

- `string`: Lexicographic (alphabetical)
- `enum`/custom types: By the order defined in the type's `values` list (not alphabetical)
- `date`: Chronological
- `datetime`: Chronological, to the second (interleaves with `date`)
- `integer`: Numeric
- `boolean`: `false` before `true`

Entities with missing values for the sort property are placed at the end.

### Default Sort Order

Entity types can declare a default sort order in the schema. This is used when no explicit
sort is specified in a query or CLI command:

```yaml
entities:
  ticket:
    label: Ticket
    id_prefix: "TKT-"
    default_sort:
      - property: priority
      - property: due_date
        direction: asc
    properties:
      # ...
```

Each entry in `default_sort` is a sort criterion applied in order (first entry is the primary key).
The `direction` field is optional and defaults to `"asc"`. Supported values: `"asc"` or `"desc"`.

You can sort by any property defined on the entity, plus two virtual properties:

- `id` — sorts by entity ID
- `modified` — sorts by file modification time

### Sort in Search Queries

The TUI search screen and data entry search bar support a `sort:` clause:

```text
sort:priority                     # sort by priority ascending
sort:priority:desc                # sort by priority descending
sort:id:desc                      # sort by entity ID descending
sort:modified:desc                # sort by modification time (newest first)
sort:priority:desc sort:title     # multi-sort: priority desc, then title asc
```

When no `sort:` clause is present:

1. If all results are the same entity type and that type has `default_sort`, it is used
2. Otherwise, results are sorted by ID ascending

## Custom Validation Rules

Define validation rules to enforce business constraints on your entities.
Validation rules use the same filter syntax as `--where` filters.

### Validation Rule Structure

```yaml
validations:
  - name: rule-identifier # Unique name for the rule
    description: "Human-readable description shown in output"
    entity_type: requirement # Optional: limit to specific type
    faces: [published] # Optional: limit to specific content states
    per: entity # Optional: judge each entity once ("face" is the default)
    when: # Optional: IF these conditions match...
      - "status=accepted"
    then: # THEN these must be true
      - "priority!="
    when_condition: "..." # Optional: expression, ANDed with `when`
    then_condition: "..." # Optional: expression, ANDed with `then`
    severity: error # Optional: "error" or "warning" (default)
    enforce: write # Optional: refuse a write that breaks the rule
```

### How Validation Rules Work

1. **Select entities**: If `entity_type` is specified, only those entities are checked
2. **Select content states**: Every state is checked by default. If `faces` is
   specified, only those states are. With `per: entity`, each entity is
   checked once, on one state (see below)
3. **Apply when filter**: If `when` is specified, only entities satisfying ALL when conditions are subject to the rule
4. **Check then conditions**: Matched entities must satisfy ALL `then` conditions
5. **Report violations**: Entities that match `when` but don't satisfy `then` are reported

### `faces:` — scoping a rule to content states

If a type declares `faces:`, each state is a separate row and **every one is
validated**. A rule with no `faces:` key therefore applies to all of them.

That default is deliberate: a rule is a correctness claim, and the safe
direction for a claim is to check more rather than less. A rule that silently
skipped a state would let `rela validate` report a clean run over data it never
looked at — worse than no check, because it is a claim.

Set `faces:` when the rule is genuinely about particular states:

```yaml
validations:
  - name: published-policy-needs-owner
    entity_type: policy
    faces: [published]
    then: ["owner!="]
```

Without the scope, that rule reports every unfinished draft as a violation, and
a validator that cries wolf gets ignored.

Name faces as you declared them. A face no type declares is a **load error**: the rule would match
nothing and pass forever while appearing to guard something.

Violations report which state they are about, so an entity with a valid bare
face and an invalid translation is unambiguous in the output. The CLI prints
`ID@face`; JSON and the MCP `analyze` tool carry a `face` field.

### `per: entity`: one finding per entity

Some rules are about the entity, not about one of its states. "Every procedure
has a task" is answered by the procedure's links, and an identity-scoped link
belongs to the whole entity: it is the same on every face. Checked per face,
such a rule reports a procedure with two faces twice for one missing task.

Set `per: entity` for those rules:

```yaml
validations:
  - name: procedure-has-task
    entity_type: procedure
    per: entity
    then_condition: "related(entity, 'covered_by', { type = 'task' })"
```

The rule then judges each entity once, on one row:

- the face the schema's `default_world` serves, or
- the first face in `faces:` order that the entity has, when that world
  excludes the entity. So a procedure that exists only as a draft is still
  checked.

The default, `per: face`, checks every row as described above. On a type
without faces, the two values mean the same.

Keep `per: entity` for rules about links. It reads the properties, `when:`
conditions and content of the chosen row only, so a defect in another face's
properties is not reported. An outgoing `relations:` constraint also counts the
chosen row's edges only. So use `per: face` for a rule about a relation with
`scope: content`, where each face has its own edges.

`per: entity` cannot be combined with `faces:`, which picks rows by name, or
with `enforce:`, because the write path judges the row being written. Both are
load errors.

In the data-entry app and over MCP, rules are checked with the reader's
access. The row is then chosen among the faces the reader may read, so a
reader who sees only the draft face is shown the draft. A `related()`
condition cannot be answered when its first relation is outgoing and the
reader reads the rule's own type only on named faces. The rule then reports
that it did not run.

A row that cannot be decrypted, such as a git-crypt file in a checkout
without the key, is not judged, because its properties cannot be read. The
run lists it as not checked and does not report a clean pass. A
`per: entity` rule judges such an entity on a face that can be read.

### `when:` vs `when_condition:` — two dialects, on purpose

`when:`/`then:` take **filter clauses** (`status=accepted`, `priority!=`) — one
property, one operator, one value, ANDed together. `when_condition:` and
`then_condition:` take a **predicate expression**, the same language as the
CLI's `--filter` flag and ACL `when:` rules. Expressions add boolean
composition, parentheses, and host functions — including date arithmetic:

```yaml
validations:
  - name: stale-open-tasks
    description: "an open task due within a week must have an owner"
    entity_type: taak
    when:
      - "status=open"
    when_condition: "days_between(entity.due, today()) <= 7"
    then_condition: "entity.owner ~= nil and entity.owner ~= ''"
    severity: error
```

Both keys are optional and independent — mix filter clauses and expressions
freely; everything present is ANDed.

Why two keys rather than one that accepts either? Because the syntaxes overlap.
The filter parser reads `days_between(entity.due, today()) <= 7` as a filter on
a property literally named `days_between(entity.due, today())`. Choosing the key
states which dialect you meant. A clause that names a property the type does
not declare stops the schema from loading (see "Load-time checks" below), so
the mistake shows up at once.

### Load-time checks

The schema does not load when a validation rule could not run correctly.
`rela validate`, the server and every CLI command that opens the project refuse
it, and the error names the rule, the clause and the entity type. The checks
are:

- every `when:` and `then:` clause parses, names a declared property that is
  not a roll-up, uses an operator the property's type supports, and has a value
  of that type (`count>many` on an integer is refused);
- `when_condition:` and `then_condition:` compile on every type the rule
  applies to, and their `related(...)` calls resolve;
- every `where:` clause of a `relations:` block parses, does not read a
  roll-up, uses an operator the property's type supports, and has a value that
  fits a number, date or boolean property.

A rule without `entity_type:` applies to every type. On such a rule, a `when:`
clause that names a property a type lacks leaves that type out: the rule does
not apply to it. The rule's other clauses and conditions must then work on
every type that remains, and a `when:` that leaves out every type is refused.
On a rule with `entity_type:` there is no such exclusion: an unknown property
is always an error.

A `when:` or `when_condition:` can also fail on a single entity, for example
when `regex(...)` reads its pattern from a property that holds an invalid one.
The rule is then reported as not run on that entity, and `rela validate` and
`rela analyze validations` fail. A condition that
compares an empty property by order, or passes one to a function, does not
fail: the rule does not apply to that entity. A copy guard is stricter (see
[Content states](content-states.md)).

Before this check, a broken `then:` clause reported every entity as a
violation, and a broken `when:` clause made the rule check nothing, both
without an error.

`prop=` ("is empty") and `prop!=` ("is not empty") work on every property
type. A list is empty when it has no elements. On an integer, decimal, boolean, date or datetime property, a stored
value that is not of that type counts as empty, as it does in
`when_condition:` and `then_condition:`. `rela analyze properties` reports such
values.

### Relations in conditions

`has_relation` and `count_relations` exist in transition and ACL conditions,
not in validation conditions. In a validation rule, use:

| Instead of | Write |
| --- | --- |
| `has_relation(entity, 'parent')` | `related(entity, 'parent')` |
| `count_relations(entity, 'parent') == 0` | `not related(entity, 'parent')` |
| `count_relations(entity, 'parent') >= 2` | a `relations:` block with `min: 2` (see "Relation Cardinality Validation") |

`related(...)` also walks a relation backwards by its inverse name. A rule that
calls `has_relation` or `count_relations` fails to load with an error that names
the replacement.

Note that a date literal in an expression is a **string**:
`entity.due <= '2026-08-25'`. It is parsed against the property's declared
format when the expression compiles.

### Example Validation Rules

```yaml
validations:
  # Accepted requirements must have a priority
  - name: accepted-needs-priority
    description: "Accepted requirements must have a priority assigned"
    entity_type: requirement
    when:
      - "status=accepted"
    then:
      - "priority!="
    severity: error

  # All decisions should have a rationale (no 'when' = applies to all)
  - name: decisions-need-rationale
    description: "Decisions should have a rationale documented"
    entity_type: decision
    then:
      - "rationale!="
    severity: warning

  # High priority requirements must have a description
  - name: high-priority-needs-description
    description: "High priority requirements need detailed descriptions"
    entity_type: requirement
    when:
      - "priority=high"
    then:
      - "description!="
    severity: warning

  # ADRs should follow naming convention
  - name: adr-naming-convention
    description: "ADRs should follow the ADR-NNN naming pattern"
    entity_type: decision
    then:
      - "title=~^ADR-\\d+:"
    severity: warning
```

### Filter Operators in Validations

Validation rules support the same operators as `--where` filters, except that
`when:` and `then:` accept only `=` and `!=` on a list of strings or enum values:

| Operator | Example                | Description                                       |
| -------- | ---------------------- | ------------------------------------------------- |
| `=`      | `status=accepted`      | Equals (supports glob patterns with `*`)          |
| `!=`     | `owner!=`              | Not equals (use empty value to check "has value") |
| `<`      | `risk_score<5`         | Less than (dates, integers)                       |
| `<=`     | `deadline<=2025-12-31` | Less than or equal                                |
| `>`      | `priority>low`         | Greater than                                      |
| `>=`     | `created>=2025-01-01`  | Greater than or equal                             |
| `=~`     | `title=~^ADR-\\d+`     | Regex match (strings and enums)                   |

### Content Validation

In addition to property-based conditions, validation rules can check markdown content structure
using the `content` field. This validates the presence of required headers in entity markdown files.

```yaml
validations:
  - name: adr-structure
    description: "ADRs must have Context and Decision headers"
    entity_type: decision
    when:
      - "status=accepted"
    content:
      required-headers:
        - "## Context"
        - "## Decision"
```

#### Required Headers

The `required-headers` field accepts a list of header checks. Each check can be:

1. **Exact match** (string): The header must match exactly, including the `#` prefix

   ```yaml
   required-headers:
     - "## Context" # Requires exactly "## Context"
     - "### Details" # Requires exactly "### Details"
   ```

2. **Pattern match** (regex): Use the `pattern:` prefix for flexible matching

   ```yaml
   required-headers:
     - pattern: "## (Alternative|Alternatives)" # Matches either spelling
     - pattern: "## .+ Analysis" # Matches any "## X Analysis" header
   ```

#### Content Validation Example

```yaml
validations:
  # ADRs must follow the standard structure
  - name: adr-required-sections
    description: "Accepted ADRs must have Context, Decision, and Consequences sections"
    entity_type: decision
    when:
      - "status=accepted"
    content:
      required-headers:
        - "## Context"
        - "## Decision"
        - "## Consequences"
    severity: error

  # User stories should have acceptance criteria
  - name: story-acceptance-criteria
    description: "User stories should have acceptance criteria"
    entity_type: requirement
    when:
      - "title=~^As a"
    content:
      required-headers:
        - pattern: "## (Acceptance Criteria|AC)"
    severity: warning
```

#### How Content Validation Works

1. Headers are extracted from the entity's markdown content using a proper parser
2. Headers inside code blocks (fenced or indented) are ignored
3. Each required header is checked against the extracted headers
4. If any required header is missing, the entity violates the rule

### Relation Cardinality Validation

The `relations` field asserts how many **outgoing** relations of a given type an
entity has, optionally restricted to targets whose own properties match a filter.
This expresses workflow gates like "a done ticket must have a completed review
checklist" or "a done ticket must have no open critical review-responses" — a
constraint that spans two entities, which property/content checks cannot.

```yaml
validations:
  # A done ticket must link to at least one completed review checklist.
  - name: done-ticket-needs-review
    description: "Done tickets must have a completed review checklist"
    entity_type: ticket
    when:
      - "status=done"
    relations:
      has-review: # keyed by relation type
        where: # target must match ALL of these (same syntax as when/then)
          - "status=done"
        min: 1 # at least one matching relation
    severity: error

  # A done ticket must have no open critical review responses.
  - name: done-ticket-no-open-critical
    description: "Done tickets cannot have open critical review responses"
    entity_type: ticket
    when:
      - "status=done"
    relations:
      has-review-response:
        where:
          - "status=open"
          - "severity=critical"
        max: 0 # no matching relation allowed
    severity: error
```

Each entry under `relations` is keyed by a relation type and supports:

| Field         | Meaning                                                              |
| ------------- | -------------------------------------------------------------------- |
| `where`       | Filters on the **far** entity's properties (ANDed). Omit to count every one. Uses the same operators as `--where`. |
| `direction`   | `outgoing` (default) counts edges the entity is the SOURCE of; `incoming` counts edges it is the TARGET of. |
| `target_type` | Restricts the count to far entities of this type. Omit to count every type the relation reaches. |
| `min`         | Require at least this many matching relations.                      |
| `max`         | Require at most this many matching relations.                       |

At least one of `min`/`max` must be set. The check counts relations of the keyed
type whose far entity satisfies every `where` condition, then reports a
violation when the count falls outside `[min, max]`. It runs only for entities
that match `when`.

Counting is per **edge**, not per distinct far entity: two edges to the same
entity count two. When the constraint has a `where` or `target_type`, an
edge whose far entity cannot be checked counts against `max` and does not count
toward `min`. Examples are a missing entity and a property in `where` whose
value is not of the declared type. An edge that another `where` clause excludes
does not count at all. The schema fails to load when a `where` clause reads a
roll-up, uses an operator the property's type does not support, or compares a
number, date or boolean with a value of another type.

### Direction and target type

A constraint counts outgoing edges unless you say otherwise, so every rule
written before these keys existed keeps its meaning.

`direction: incoming` is for a claim about edges that point AT the entity. If
tasks link to the procedure they cover, then from the procedure there is
nothing outgoing to count:

```yaml
- name: procedure-heeft-open-taak
  description: "An adopted procedure needs an open task"
  entity_type: procedure
  faces: [vastgesteld]
  relations:
    gaat_over:
      direction: incoming
      target_type: taak
      where:
        - "status!=gereed"
      min: 1
  severity: error
```

`target_type` matters when a relation reaches more than one type. Here
`gaat_over` accepts both a `taak` and a `terugkerend` (a recurring schedule),
so the count alone cannot say WHICH was found — "has a task" and "has a
schedule" are different claims over one relation. A `where` clause cannot
express it either: those filter an entity's *properties*, and a type is not a
property.

Setting `target_type` also lets rela check `where` against that type when the
schema loads, rather than leaving a mistyped property to misbehave at check
time.

Both keys are validated at load. These are all load errors, because each one
would otherwise produce a rule that counts nothing and therefore passes
forever:

- a `direction` that is not `outgoing` or `incoming`
- `direction` on a `symmetric: true` relation — a symmetric edge is stored
  once with no preferred direction, so honouring direction would give the two
  endpoints different counts for the same relationship
- a `target_type` that is not a declared entity type
- a `target_type` the relation cannot reach on the side `direction` selects
- a `where` property that **none** of the reachable far types declares (a
  property only some of them declare is fine — that is the normal case for a
  relation spanning several types)

**Outgoing counts are per face.** On a row of a faced entity, an outgoing
constraint counts the identity-scoped edges plus the content-scoped edges of
that row's face, as `has_relation` and `count_relations` do. A link that only
the draft has does not satisfy `min: 1` on the published face. A `lua:` rule
that calls `rela.get_relations` gets the edges of every face, and must check
`from_face` itself.

**Upgrading.** An outgoing constraint used to count the edges of every face on
each row. On a faced type with a content-scoped relation, `rela analyze` can now
report a `min:` violation on a face that lacks the edge, and no longer reports a
`max:` violation caused by another face's edges.

> **Incoming counts are entity-level.** An edge records the face of its tail
> but has no head face, so an incoming edge cannot be attributed to one face of
> the entity it arrives at. Since each face is validated as its own row, an
> incoming constraint on a faced type reports one violation per face for a
> single underlying defect. Set `per: entity` to judge the entity once. Use
> `faces:` only when the claim is about particular states, as in the example
> above: it skips every entity that lacks those states.

### Load-time validation of a `relations:` block

> Unknown keys inside a validation rule are rejected at load time, so a
> misspelled or mis-nested block (e.g. `relationz:`) fails loudly rather than
> being silently ignored. The same applies inside the block: an undeclared
> relation type, a constraint with neither `min` nor `max`, and bounds nothing
> can satisfy (`min: 5, max: 2`) are all load errors. A constraint that cannot
> be evaluated at check time is reported too — it never counts as satisfied.

`where` is matched against the **target** entity with the same type-aware
semantics as `when`/`then`, which is worth knowing when porting hand-written
comparisons:

- `*` and `?` are wildcards, not literal characters.
- On a list-valued property, `=` means "contains this element".
- Values are coerced to the property's declared type, so `count=007` matches a
  stored `7`, and a date matches its timestamp form.

Relations and targets are read through the same visibility rules as everything
else, so a constraint counts what the acting identity can **see**. A gate is
not a global invariant: an edge is skipped when either endpoint is invisible,
so two users can legitimately get different verdicts on the same graph. The CLI
and CI read unrestricted, so the verdict that enforces the workflow sees the
whole graph.

### Lua Validation

For complex validation logic that goes beyond property filters and content checks, you can use
Lua scripts. This enables cross-entity lookups, custom calculations, and sophisticated business rules.

#### Inline Lua Code

Use the `lua` field for short validation logic:

```yaml
validations:
  - name: status-required
    description: "Status must not be empty"
    entity_type: ticket
    lua: |
      local status = entity.properties.status
      if status == nil or status == "" then
        return { message = "Status is required" }
      end
      return nil
    severity: error
```

#### External Lua Scripts

For longer scripts, use `lua_file` to reference a script in the `validations/` directory.
Use `lua_args` to pass parameters to the script (available as `rela.args`):

```yaml
validations:
  - name: component-coverage-high
    description: "Critical components need 90% coverage"
    entity_type: component
    when:
      - "criticality=high"
    lua_file: check-coverage.lua
    lua_args: ["90"]
    severity: error
  - name: component-coverage-standard
    description: "Components need 80% coverage"
    entity_type: component
    lua_file: check-coverage.lua
    lua_args: ["80"]
    severity: warning
```

```lua
-- validations/check-coverage.lua
-- Entity is available as a global variable
-- Arguments are available via rela.args

local min_coverage = tonumber(rela.args[1]) or 80

local coverage = entity.properties.test_coverage
if coverage == nil then
  return nil  -- No coverage data, pass
end

-- Parse percentage (e.g., "85%" -> 85)
local value = tonumber(string.match(coverage, "(%d+)"))
if value == nil then
  return nil  -- Can't parse, pass
end

if value < min_coverage then
  return { message = "Coverage is " .. value .. "%, minimum is " .. min_coverage .. "%" }
end
return nil
```

#### Entity Context

The `entity` global variable provides access to the entity being validated:

| Field               | Type   | Description                       |
| ------------------- | ------ | --------------------------------- |
| `entity.id`         | string | Entity ID (e.g., "REQ-001")       |
| `entity.type`       | string | Entity type (e.g., "requirement") |
| `entity.properties` | table  | Property key-value pairs          |
| `entity.content`    | string | Markdown body content             |

Access properties directly via `entity.properties.status` or `entity.properties["my-field"]`.

#### Cross-Entity Lookups

Lua validation scripts have read-only access to the workspace for cross-entity validation:

```lua
-- Get another entity by ID
local related = rela.get_entity("REQ-001")
if related and related.properties.status ~= "approved" then
  return { message = "Related requirement must be approved" }
end

-- List entities by type
local components = rela.list_entities("component")
for _, comp in ipairs(components) do
  -- Check each component...
end

-- Trace dependencies
local deps = rela.trace_from(entity.id, 2)
for _, step in ipairs(deps.path) do
  -- Check dependency chain...
end
return nil
```

#### Return Value Semantics

Lua scripts return `nil` to pass validation, or a table (or array of tables) to report violations:

```lua
-- Pass: return nil or nothing
return nil

-- Single violation with custom message
return { message = "Status is required" }

-- Single violation with custom severity (overrides rule default)
return { message = "Consider adding a description", severity = "warning" }

-- Multiple violations from one rule
return {
  { message = "Missing owner", severity = "warning" },
  { message = "Priority not set", severity = "error" }
}
```

Each violation table has:

| Field      | Type   | Description                                                      |
| ---------- | ------ | ---------------------------------------------------------------- |
| `message`  | string | Custom error message (required)                                  |
| `severity` | string | `"error"` or `"warning"` (optional, defaults to rule's severity) |

##### `message` is per-entity; `description:` is per-rule

The two are reported side by side, never one instead of the other. The
rule's `description:` names the rule and is the same for every entity
that violates it; `message` says what is wrong with *this* entity and
what to do about it. That is the point of writing a rule in Lua: when a
defect has several shapes, the remedy differs per shape.

```lua
-- rule description: "Elke procedure moet een terugkerende taak hebben"
local task = rela.trace_from(entity.id, 1)
if #task == 0 then
  return { message = "geen terugkerende taak gekoppeld" }
end
if all_exhausted(task) then
  return { message = "alleen uitgeputte taken; plan een nieuwe" }
end
return nil
```

`rela analyze validations` groups violations under the rule description
and appends each entity's message:

```text
⚠ Elke procedure moet een terugkerende taak hebben (2):
  PROCEDURE-91XS: Toegangsbeheer — geen terugkerende taak gekoppeld
  PROCEDURE-MCBL: Incidentbeheer — alleen uitgeputte taken; plan een nieuwe
```

In `-o json` the message is its own field alongside the description:

```json
{
  "RuleName": "procedure-needs-task",
  "Description": "Elke procedure moet een terugkerende taak hebben",
  "Message": "geen terugkerende taak gekoppeld",
  "EntityID": "PROCEDURE-91XS"
}
```

A rule that returns no message (every non-Lua rule) reports the
description alone.

#### Security and Sandboxing

Lua validation runs in a sandboxed environment:

- **Read-only workspace**: Scripts cannot create, update, or delete entities
- **Execution timeout**: Scripts are terminated after 5 seconds to prevent infinite loops
- **Path restrictions**: `lua_file` scripts must be in the `validations/` directory with `.lua` extension
- **No file I/O**: Scripts cannot read or write files directly

Errors in Lua scripts (syntax errors, runtime errors, timeouts) are logged and the validation
rule is skipped ("fail open") to avoid blocking the entire validation run.

### Running Validations

```bash
# Run only custom validations
rela analyze validations

# Run all analyses including validations
rela analyze all
```

### Validation Output

```text
$ rela analyze validations
✗ Accepted requirements must have a priority assigned (2):
  REQ-003: User authentication
  REQ-007: Data encryption
⚠ Decisions should have a rationale documented (1):
  DEC-002: Use PostgreSQL
Found 2 errors, 1 warnings across 2 rules
```

With `-o json`, the result lists violations in `details` and the rules that did
not run in `errors`. Each error has the rule's `name` as `rule`, a `kind`
(`load` when the rule could not start or its `when` failed on one entity, `script` when its Lua failed on one
entity), the `entity_id` for a script error, and a `message`. The status is
`error` and the exit code 1 whenever `errors` is not empty; the result never
says the rules passed. `rela validate --check validations -o json` and the MCP
`analyze` tool with `check: validations` report the same list. The MCP tool
adds the kind `not_checked` for a rule whose entities could not be read; the
cause goes to the server log.

### Severity Levels

- **error**: Critical violations that should be fixed. Displayed with ✗
- **warning**: Recommendations that may need attention. Displayed with ⚠

### Enforcing a rule on write (`enforce: write`)

A validation rule only reports by default: `rela analyze validations` and the
analyze page list its violations, and a write that breaks it still succeeds.
Add `enforce: write` to make every write check the rule. A write whose new
state breaks the rule is refused with `422 validation_failed`:

```yaml
validations:
  - name: rechtsgrond-bij-beoordeling
    description: Een verwerking ter beoordeling heeft een rechtsgrond.
    entity_type: verwerking
    enforce: write
    when: ["versiestatus=ter_beoordeling"]
    then: ["rechtsgrond!="]
```

With this rule, setting `versiestatus` to `ter_beoordeling` on a record without
a `rechtsgrond` is refused. Setting both in one write is accepted.

The rule is checked against the state the write stores:

- An update or patch is checked after its update triggers ran.
- A create is checked as the caller sent it, with template defaults applied,
  and again when its `created` triggers write. The create is stored before
  those triggers run, so if a trigger breaks the rule, the create reports
  that the entity was created but the rest of the create failed. The entity
  stays stored without the trigger's values; do not retry the create.
- Copies, conversions and restores are checked on the row they write.

The refusal lists the rule in `errors[]` with code `rule` and an empty JSON
pointer, because a rule is about the whole entity. Its message names the rule
and quotes the `description`, never a property value. The rule keeps running in
`rela analyze validations`, which finds the rows stored before the rule was
enforced.

An enforced rule reads the entity being written, and may count its relations
(see "Rules that read relations" below). It may use `entity_type`, `faces`,
`when`, `then`, `when_condition` and `then_condition`. The schema fails to load
when an enforced rule also has:

- `lua`, `lua_file` or `lua_args`: an enforced rule runs on every write of
  its types, and Lua never runs there. To require a Lua rule before one
  explicit step, such as publishing, name it in a copy's `guard.validations`
  (see [Content states](content-states.md)).
- `relations`: use a `related(...)` condition instead.
- `content`: an enforced rule checks properties only.
- a roll-up property: a roll-up is computed when it is read, so a write does
  not carry it.
- `severity: warning`: a rule that refuses a write reports an error. Without
  `severity`, an enforced rule is an error.
- no `then` or `then_condition`: the rule would check nothing.

A `when` condition that cannot be evaluated refuses the write, so a value of
the wrong type cannot switch the rule off. A `when` condition whose properties
are all unset does not apply: `entity.amount > 10000` does not refuse a record
without an amount.

A condition that does not compile stops the server or command at startup.
The Configure screen cannot add or remove `enforce`, remove an enforced rule,
or change what it checks (`entity_type`, `faces`, `when`, `when_condition`,
`then`, `then_condition`). Change those in `schema.yaml`.

Whether a write is refused depends on the values the rule reads. If the rule
reads a property that a role cannot see because of `visible:`, a writer with
that role learns something about the value from the refusal. The server logs a
warning at startup for each such rule. Write the rule on properties every
writer of the type may read.

#### Rules that read relations

An enforced rule may ask whether the entity has a relation, with
`related(entity, '<relation>')` in `when_condition` or `then_condition`:

```yaml
validations:
  - name: behandelplan-nodig
    description: Een risico in behandeling heeft een behandelplan.
    entity_type: risico
    enforce: write
    when: ["status=in_behandeling"]
    then_condition: "related(entity, 'heeft_behandelplan')"
  - name: toepasbaar-implementeert-control
    description: Een toepasbare maatregel implementeert een control.
    entity_type: maatregel
    enforce: write
    when_condition: "entity.toepasbaar == true"
    then_condition: "related(entity, 'implementeert', {type = 'control'})"
```

The relation may be named by its inverse name to read incoming relations. The
only constraint the third argument may have is `type`, and it is required when
the relation reaches more than one type. The schema fails to load when the rule
follows more than one relation, constrains properties or ids of the far end,
uses a content-scoped or symmetric relation, or is on a type with `faces:`.

A relation rule refuses a write only when the write turns a satisfied rule
into a broken one. This has three effects:

- A create of the entity itself is never refused. A new entity has no
  relations yet, and the client links them after the create. Create the risk,
  link its plan, then set the status; or create it in `in_behandeling` and link
  the plan next. The `relations` of a data-entry POST are written after the
  create and checked as relation creates: a refused edge returns a 422, and
  the new entity stays stored without that edge.
- A row that already breaks the rule stays editable. `rela analyze validations`
  finds it.
- Leaving the rule's `when` is always allowed.

These writes are checked:

| Write                                                | Checked on                     |
| ---------------------------------------------------- | ------------------------------ |
| Update or patch of the entity                        | The entity                     |
| Create of a relation the rule reads                  | Both ends                      |
| Delete of a relation the rule reads (also If-Match)  | Both ends                      |
| PATCH `relations` (`data`, `add`, `remove`)          | Both ends of each changed edge |

A data-entry PATCH that changes properties and relations in one request is
judged on the state it leaves: setting `status` to `in_behandeling` and adding
the plan in one PATCH is accepted. The properties and the edges a rule reads
are written in one transaction, after every check of both has passed. So when
the access control, a bound or the rule of the far end refuses the plan, the
status is not stored either. The edges of one relation that a PATCH writes are
checked together, so removing two of three plans is judged once.

These writes are not checked:

- Entity creates, copies, conversions and restores.
- The relations a batch or a linked create writes (flow and realtime outputs,
  conversions), also when both ends already existed.
- Entity deletes, including the relations a cascade delete removes. A rule on a
  neighbor the caller cannot see would otherwise refuse the delete, and so
  reveal the neighbor.
- Relations written by triggers. They are written after the update that
  fires them, so an update is judged on the relations it finds, and a
  trigger that would link the required relation cannot satisfy the rule.

The relations are counted without access control: a relation to an entity the
caller cannot read counts. So the verdict is the same for every writer, and the
same as in `rela analyze validations`. The refusal names the rule and quotes its
description, never a related entity. It does show whether an end the caller
can read has another relation the rule counts. On a relation create or delete
that end may be the far end, so the refusal can show that it has a relation to
an entity the caller cannot see. `docs/acl-security.md` records this channel.

Each check reads the relations of the ends once and the type of each far end
once, in the transaction of the write.

Writes that bypass the write path do not check the rule: `rela import` without
`--mapping` and data migrations write to the store directly. `rela import
--mapping` writes through the entity manager, so it checks the rule.

The deployment's validation mode is a separate setting: it decides whether a
missing required property or an invalid value refuses a write (see "Validation
mode" in the CLI reference).

### Tips

1. **Start with warnings**: Begin with `severity: warning` and promote to `error` once your data is cleaned up
2. **Use specific entity types**: Narrow rules to specific types when possible for clearer error messages
3. **Combine with cardinality**: Use cardinality constraints for a fixed bound on
   a relation, and a validation with `related(...)` when the relation is needed
   only in some states
4. **Check for empty values**: Use `property!=` to require that a property has any value

## Declared Piles

A pile is a personal stack of entities that one user collects (see Piles in
the data entry guide). The top-level `piles:` block declares piles that every
user has, such as favorites and notifications:

```yaml
piles:
  favorites:
    name: Favorites
    icon: star
  inbox:
    name: Notifications
    icon: bell
    on_repeat: bump
    read_state: true
    auto_read: on_open
    clear_read_after: 7d
    expire_after: 90d
    reasons:
      done: completed a task
      assigned: assigned you
```

The key (`favorites`, `inbox`) names the pile in trigger `notify` outputs, `pile:`
navigation entries and toggles. A key starts with a lowercase letter and holds
lowercase letters, digits, `-` and `_`.

| Field              | Required | Description                                                                                      |
| ------------------ | -------- | ------------------------------------------------------------------------------------------------ |
| `name`             | yes      | The name users see.                                                                              |
| `icon`             | no       | A pile icon: `layers`, `star`, `flag`, `bookmark`, `inbox`, `folder`, `tag`, `heart`, `clock`, `target` or `bell`. Defaults to `layers`. |
| `on_repeat`        | no       | What adding an entity that is already on the pile does. `keep` (default) leaves it where it is. `bump` moves it to the top and marks it unread. |
| `read_state`       | no       | Items are read or unread, and users can mark them read. Required for `notify`.                   |
| `auto_read`        | no       | `off` (default) or `on_open`: an item becomes read when its owner opens the entity. Needs `read_state`. |
| `clear_read_after` | no       | Drop an item this long after it was read. Needs `read_state`.                                    |
| `expire_after`     | no       | Drop an item this long after it was added, read or not.                                          |
| `reasons`          | no       | Reason keys a `notify` output may record, each with the text users see.                          |

A duration is a Go duration such as `12h` or `90m`, or a whole number of days
or weeks such as `7d` or `2w`. It must be positive.

A declared pile differs from a pile a user makes:

- Every user has it. It is created the first time the user's piles are read.
- It is locked. Users cannot rename, re-icon or delete it. Its name and icon
  always come from the schema.
- It does not count toward the limit of 50 piles, and its name does not clash
  with the user's own piles.
- When it is full, read items are dropped before unread ones, so a new
  notification always lands.
- Expired items are hidden at once and removed on the next write.

Removing a pile from the schema does not delete it. Each user keeps it as an
ordinary pile they can rename or delete.

`piles:` is allowed only in the root schema file, not in an included file.

## Proposal lifetimes

A changeset of proposal mode copies entity content, so it expires. The
top-level `proposals:` block sets how long:

```yaml
proposals:
  open_for: 7d
  submitted_for: 30d
```

| Key             | Default | Meaning                                                   |
| --------------- | ------- | --------------------------------------------------------- |
| `open_for`      | `7d`    | How long a changeset stays open before it is submitted.   |
| `submitted_for` | `30d`   | How long a submitted changeset waits for a review.        |

Both take a Go duration such as `12h`, or whole days or weeks such as `7d` or
`2w`. Each is at most `366d`; a longer or unreadable value fails the schema
load. A changed value applies to changesets opened or submitted after the
schema reloads; existing expiries stay.

## Automations

Rules that run when an entity changes are now declared in `flows.yaml`
under `triggers:`, not in `schema.yaml`. See
[Triggers](flows.md#triggers) in the flows guide for every key, output and
load check.

A schema that still declares `automations:`, in the root file or in an
included file, does not load. Run `rela migrate` to move them. See
[Moving from schema.yaml automations](flows.md#moving-from-schemayaml-automations).
