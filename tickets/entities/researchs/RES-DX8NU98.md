---
id: RES-DX8NU98
type: research
title: 'Model packages: format, config pipeline and dependencies'
summary: Packages are Lua entrypoints in an operator-ordered config pipeline; each step's delta is classified with the Configure allowlist; data ships as migrations; dependencies by minimal version selection
status: done
---

# Design draft: rela model packages (issue 390)

Status: draft for discussion. Nothing implemented.

## 1. Goal

A model author can publish a domain model (schema, UI, access roles,
automations, example data, docs) as one unit. Another person can inspect it, see
exactly what it can do, and install it without anything running.

Non-goals for now: a hosted catalog, paid packages, signing infrastructure.

## 2. Principles

1. **A package is ordinary project files plus a manifest.** No new config
language. Every file in a package is a file rela already reads.
2. **Install runs nothing.** No Lua, no commands, no triggers, no migrations,
no tests. Example data is imported raw, as `rela db import-fs` does, so no
trigger fires on it.
3. **Safe means what the Configure space may write.** `internal/configedit`
already classifies every config key as `editable` or `locked`, and a test fails
on an unclassified key. A package key that Configure may write is declarative.
Every locked key is a capability. One classification serves both, so a new key
cannot be safe in one place and unsafe in the other. Unknown keys count as
capabilities (fail closed).
4. **Declared must equal detected.** The manifest lists the package's
capabilities. The inspector detects them from the files. Any difference is an
error, not a warning, so a manifest cannot hide what the files do.
5. **Everything is namespaced.** The package name is its namespace. Every
type, relation, role, view, form and space it declares carries the prefix. A
package cannot declare or change a name outside its namespace.
6. **Postgres first.** Install writes through the project-files seam, so it
works where config lives in the database, not only on disk.

## 3. What can go in a package

| Layer        | Files and keys                                                                                     | Class        |
| ------------ | -------------------------------------------------------------------------------------------------- | ------------ |
| Model        | `schema.yaml` fragment: types, entities, relations, validations, abstract types and variants      | declarative  |
| Presentation | `app.yaml` fragment: forms, lists, views, kanbans, calendars, gantts, grids, dashboards, one space | declarative  |
| Templates    | `templates/entities/*.md`, `mail-templates.yaml` text                                              | declarative  |
| Access       | `acl.yaml` fragment: roles, role relations, `visible:` grants                                     | capability   |
| Automation   | `flows.yaml` triggers with `set`, `relate`, `create` only                                          | capability   |
| Code         | `scripts/`, `lib/`, trigger `script:` and `lua:`, action, document and command `script:`/`command:`, `schedules.yaml`, schema `transforms:` and `checkers:`, mail `script:`, migration Lua steps | capability |
| Integration  | `webhooks:` (an inbound write endpoint), Lua use of `http`, `ai`, `mail`                           | capability   |
| Content      | `data/entities/`, `data/relations/` example data                                                   | declarative  |
| Docs         | `README.md`, `docs/*.md`                                                                           | declarative  |
| Tests        | `tests/` for `rela test`                                                                           | capability (never run on install) |

Access and automation run no code, but they change who sees what and write data
without per-record ACL checks. So they are shown and approved like code.
Configure already judges triggers against the ACL (`CheckTriggerACL`); the
installer reuses that check.

Never in a package: `.rela/` (secrets, mail transport, user defaults),
`realtime.yaml`, `desktop.yaml`, `connections.yaml`, `remotes.yaml`, records
retention settings. These describe a deployment, not a model.

## 4. Layout

```text
rela-package.yaml        # manifest
schema.yaml              # namespace: <package>
app.yaml                 # fragment
acl.yaml                 # optional
flows.yaml               # optional
mail-templates.yaml      # optional
templates/entities/
scripts/  lib/           # optional, code
data/entities/  data/relations/   # optional example data
docs/  README.md
tests/                   # optional
```

Paths must stay inside the package root. Symlinks are rejected.

## 5. Manifest

```yaml
package: crm                 # name and namespace
version: 1.2.0               # semver
title: Simple CRM
description: Contacts, companies and deals.
license: MIT
source: https://github.com/example/rela-crm
rela: ">=0.40"               # minimum rela version

components:                  # named parts; files not listed belong to "core"
  core:
    required: true
  kanban:
    description: Deal pipeline board.
    files: [app.yaml#kanbans.deals]
  mail-digest:
    description: Weekly digest mail.
    files: [scripts/digest.lua, schedules.yaml]

capabilities:                # must match what the inspector detects
  acl_roles: [crm.sales, crm.viewer]
  automations: [flows.yaml#triggers.deal-won]
  scripts: [scripts/digest.lua]
  schedules: [digest]
  network: [mail]            # Lua globals the scripts use

host:                        # what the package expects from the project
  types:
    person:                  # a host type the package relates to
      description: The people deals are assigned to.
      default: crm.contact   # used when the host binds nothing

examples: data/              # installed only when asked
```

## 6. How a package is configured

Three levels, from simple to rich.

**a. Install options.** Chosen once, at install:
- `--namespace` to rename the prefix when two packages collide.
- `--with kanban,mail-digest` to pick optional components.
- `--examples` to import the example data.
- `--allow scripts,schedules` to accept named capabilities. Without it, a
package with capabilities is refused, and the refusal lists them.

**b. Host bindings.** A package often needs a type the host already has, for
example "the people deals are assigned to". The manifest declares that need
under `host.types`. At install the user binds it to an existing type or accepts
the default. Today a bare name in a namespaced schema resolves to the root type,
so a package can depend on host types silently. Packages make that explicit: an
unbound bare reference is an inspect error.

**c. Overrides.** In a linked install (section 7) the package files stay
untouched. The host changes labels, hides fields or adds grants in its own
files, referring to the package's qualified names (`crm.deal`). An upgrade then
never conflicts with local edits.

Rejected: text parameters such as `${currency}` substituted into the files. The
files would stop being valid config on their own, the inspector would have to
judge every substitution, and a value could land in a `command:`.

## 7. Install modes

**Starter (copy).** `rela init --from <package>` creates a new project from the
package. The files become the user's own. No link back, no upgrade.

**Linked.** The package stays a separate, read-only unit inside the project and
can be upgraded and removed. Section 11 designs it.

## 8. Inspect output (sketch)

```text
crm 1.2.0  Simple CRM  (MIT)  source: github.com/example/rela-crm
digest sha256:3f1c...

Declarative
  schema   4 types, 6 relations (namespace crm)
  app      1 space, 3 forms, 2 lists, 1 kanban [kanban]
  data     40 entities, 55 relations (examples)

Needs approval
  acl      roles crm.sales, crm.viewer; grants read on host type person
  flows    trigger deal-won: set, create
  code     scripts/digest.lua uses mail [mail-digest]
  schedule digest weekly, runs scripts/digest.lua [mail-digest]

Host bindings
  person   default crm.contact

Manifest matches files: yes
```

## 9. Threats

| Threat | Answer |
| ------ | ------ |
| Code runs on install | Nothing executes; data imported raw |
| Code hidden in an innocent key | One key classification shared with Configure; unknown keys fail closed |
| Manifest lies | Declared must equal detected |
| Privilege grab through `acl.yaml` | ACL is a capability shown in full; grants on host types are listed separately |
| Shadowing host types or roles | Mandatory namespace; nothing declared outside it |
| Silent dependency on host types | Unbound bare references are an inspect error |
| Path traversal, symlinks | Paths confined to the package root |
| Upgrade swaps content | Lock file pins a digest; upgrade shows the capability diff |
| Inbound write surface | Webhooks are a capability |
| Resource exhaustion | Size and count limits on files and example data |

## 10. Phases

> Rewritten after sections 12 to 15. Earlier sections that describe static
> package files, a `data/` folder or raw example import are superseded by
> 12.8 and 14.

1. **Config pipeline core.** The config data model (12.1), a step runner,
a diff and classification per step (12.4, reusing `configedit`), and `rela
config steps`, `rela config diff`, `rela config blame`. The host is the only
step. No packages yet.
2. **Package format and starter mode.** Manifest, sandboxed Lua
entrypoints with the first helpers (13), `rela package new`, `rela package
inspect`, `rela init --from`.
3. **Linked mode.** `packages.yaml`, `packages.lock`, vendoring,
approvals enforced on load, `add`, `remove`, `verify`, `list`.
4. **Package data.** `upsert_entities`, compare-and-set, baselines,
optional example data, namespaced migration names (14).
5. **Dependencies, upgrade and exports** (15).
6. **Package tests, snapshots and operator assertions** (12.5, 13.7).

## 11. Linked mode

### 11.1 Where a package lives

The package is vendored: a full copy under `packages/<namespace>/`, kept with
the project. On the filesystem tier it is committed to git like any config. On
sqlite, `packages` joins the directories the database carries (`configDirs` in
`internal/appbuild/projectfiles_sqlite.go`). Postgres reads config from the
project directory, so nothing changes there.

Vendoring means a running server never fetches anything. Fetching happens only
in the CLI, during `add` and `upgrade`.

### 11.2 Declaring packages: `packages.yaml` and `packages.lock`

`packages.yaml` is operator-written. It says what the project wants:

```yaml
packages:
  crm:                                   # namespace
    source: git+https://github.com/example/rela-crm
    version: ^1.2                        # semver range
    components: [core, kanban]
    allow: [acl, automations]            # capability classes approved
    bind:
      person: person                     # host type for the package's "person"
    ui:
      place: space                       # space | group | hidden
```

`packages.lock` is written by the CLI. It records what was installed:

```yaml
packages:
  crm:
    version: 1.2.0
    commit: 9c1e4f2...                   # for git sources
    digest: sha256:3f1c...               # over the vendored tree
    approved:                            # one entry per capability item
      - acl: role crm.sales      digest: sha256:aa..
      - flows: trigger deal-won  digest: sha256:bb..
```

**Approval is enforced at load, not only at install.** On every load the loader
recomputes the vendored tree's digest and the capability items. A digest that
differs from the lock, or a capability item that is not in `approved` with the
same digest, stops the load with an error that names the file. So a hand edit
under `packages/` cannot add a script that nobody approved. Changes go in
overrides (11.5) or through `upgrade`.

### 11.3 How package files join the project (the core change)

> Superseded in part by 12.8: package files no longer join by themselves.
> The table below now describes what the `merge` helper does by default.

The loader adds a package layer for each kind of config file. The rule is the
same everywhere: **a package may only declare names in its own namespace, and
the host may not declare names in a package's namespace.** Within that rule,
joining is a plain union, so there is nothing to reconcile.

Outside `schema.yaml`, package files refer to their own names in qualified form
(`crm.deal`). Schema includes already qualify bare names, but the other files
have no reference-aware rewriter, so the namespace is fixed by the package. A
namespace collision at `add` is an error. Renaming a namespace at install is
left for later.

| File | What a package may contribute | Host only |
| --- | --- | --- |
| `schema.yaml` | Loaded as an implicit include with `namespace:` forced to the package namespace: types, entities, relations, validations, abstract types | `worlds`, `copies`, `checkers`, `transforms`, `records`, `piles`, `attachments`, `default_world` |
| `app.yaml` | Named sections: forms, lists, queries, views, entity views, kanbans, calendars, gantts, grids, sankeys, documents, dashboards, pages, actions, commands, webhooks; plus one `navigation:` block | `app`, `palette`, `styles`, `git`, `caldav`, `builtins`, `next_action_*`, top-level `navigation` and `spaces` |
| `acl.yaml` | Roles named `<ns>.<role>`; grants and `visible:` on its own types and on bound host types; `role_relations` on its own types | `principal_property`, membership settings, every host role |
| `flows.yaml` | Triggers and flows named `<ns>.*` | ordering of host triggers |
| `schedules.yaml`, `mail-templates.yaml` | Entries named `<ns>.*` | transport and global settings |
| `templates/entities/` | Templates for its own types | |
| `scripts/`, `lib/` | Resolved inside the package (11.4) | |
| `migrations/` | Package migrations (11.6) | |

**UI placement.** A package ships one `navigation:` block. The host decides
where it goes with `ui.place` in `packages.yaml`:
- `space`: it becomes a space with id `<ns>`. This needs a host on spaces.
If the host uses top-level `navigation:`, the loader wraps it in a space called
`main`, because the two are mutually exclusive today.
- `group`: it is appended as one group to the host navigation, or to a
named host space.
- `hidden`: the views exist and can be linked from host navigation, but
nothing is added.

**Trigger order.** Triggers fire in document order. Host triggers fire first,
then each package's triggers in `packages.yaml` order. A package trigger that
fires on a host type (a bound type) is listed separately at inspect, because it
lets a package react to host data.

**ACL.** Package roles do nothing until the host assigns them to users, through
its normal role assignment. A package cannot assign roles or grant anything to
host roles. Access is fail closed, so package types stay invisible until the
host either assigns package roles or grants its own roles on package types in
its own `acl.yaml`. The host may always refer to package names, which needs no
override.

### 11.4 Package code

A `script:` in a package file resolves under `packages/<ns>/scripts/`. `require`
in a package script searches `packages/<ns>/lib/` and the standard modules only,
never the host `lib/` or another package. Package code runs with the same
sandbox and the same principal rules as host code. It gains no extra rights by
being in a package. What it can touch is listed at inspect and approved per
item.

### 11.5 Overrides

The host adjusts a package in `overrides/<ns>/`, a tree that mirrors the package
files and holds only the keys it changes. The loader lays it over the package
layer by deep merge, with the host winning.

What an override may do follows the configedit classification:
- It may change any `editable` key: labels, help text, order, list columns,
form layout, hidden fields, enum labels.
- It may add properties to a package type. That is an extension, and the
package's validations still apply.
- It may not remove or loosen a `protective` key (guards, `permission:`,
upload `accept:`).
- A `locked` key in an override is host code and needs no package
approval. It is reviewed like any host change.

An override that targets a key the package no longer has is a load error.
`upgrade` reports such errors before anything is written.

Later, the Configure space shows package items as read-only and writes edits of
them into `overrides/<ns>/`. Configure never writes under `packages/`.

### 11.6 Package migrations

A package ships data migrations in `packages/<ns>/migrations/`, in the normal
format. In the migration state they are recorded as `<ns>/<file name>`, so they
cannot collide with host migrations or with another package. `lua` steps are
capability items. Declarative steps such as `rename_property`, `map_values` and
`drop_entities` need no code approval. Destructive steps are still listed at
`upgrade`.

Neither `add` nor `upgrade` runs a migration. They report what is pending, and
the operator runs `rela migrate data` as today. The existing shape gate already
refuses to adopt a schema whose changes need a migration, so an upgrade without
one cannot silently break stored data.

### 11.7 Commands

All package commands are CLI only. The server has no endpoint to add or upgrade
packages in this design. On a server deployment the operator runs them against
the project and deploys the result like any config change.

- `rela package add <source>`: fetch, verify, inspect, show, ask, then write
`packages/<ns>/`, `packages.yaml` and `packages.lock` together. The whole
project must load afterwards, or nothing is written. `--examples` then imports
the example data raw.
- `rela package upgrade <ns> [--to <version>]`: fetch the new version and
show one report before writing anything:
  - capability diff: new or changed items need fresh approval;
  - schema shape diff, classified as additive, drift or needs-migration;
  - new migrations, with `lua` and destructive steps marked;
  - overrides that no longer apply;
  - host references (views, grants, triggers) to removed package names.
- `rela package remove <ns>`: refused while entities of package types exist,
unless `--keep-data` (the types become drift, as for a deleted type today) or
`--drop-data` (writes a drop migration for the operator to run). Host references
to package names are listed as errors first.
- `rela package verify`: digests and approvals against the lock. For CI.
- `rela package list`: packages, versions, components, approvals.

### 11.8 Fetching and integrity

Sources: a local directory, a git URL with a tag or commit, or an https tarball.
Git fetches use a shallow clone of exactly the pinned commit, with hooks,
submodules, LFS and filters off. The digest is a sha256 over the sorted list of
paths and contents, so it does not depend on git. The lock pins both commit and
digest. A moved tag gives a digest mismatch, which is an error.

### 11.9 Package versions

Packages use semver. The inspector helps authors keep it honest: comparing two
versions of a package, a needs-migration shape change without a migration file
is an error, and a removed name in a minor version is a warning.

### 11.10 Dependencies (phase 4)

> Superseded by section 15.

A manifest may later declare `requires: [{package: contacts, version: ^1}]`.
Resolution is flat: one version per namespace in a project, and a conflict is an
error. A binding may point at another package's type (`person:
contacts.person`). The design above does not depend on this.

### 11.11 Extra threats in linked mode

| Threat | Answer |
| --- | --- |
| Someone edits a vendored file after approval | Load checks digest and approvals; the load fails |
| Upgrade adds or changes code | Approvals are per item with a digest; new items need fresh approval |
| Package reacts to or reads host data | Triggers and grants on host types only through bindings, and listed separately |
| Package widens access to host data | Cannot grant to host roles or assign roles |
| Override loosens a guard | Protective keys cannot be removed or loosened |
| Fetch runs code (git hooks, filters) | Hooks, submodules, LFS and filters off; tarballs unpacked with path checks |
| Server pulls new code at runtime | Servers never fetch; only the CLI does |

## 12. Config pipeline and package entrypoints

Decided in discussion: packages may change host config through Lua entrypoints.
They mutate a copy of the config data model; the engine diffs each step. No
forced hygiene. The operator orders the steps. Tooling makes each step's effect
visible.

### 12.1 The config data model

The input and output of every step is the config data model: one tree per file
kind (`schema`, `app`, `acl`, `flows`, `schedules`, `mail_templates`), after
config syntax migration and include merging, and before namespace and variant
expansion and validation. It is the documented YAML shape, not the Go metamodel
structs and not the files. Validation runs once on the final tree, so generated
config is judged exactly like hand-written config.

### 12.2 The pipeline

Building the config is an ordered list of steps. The operator writes it in
`packages.yaml`:

```yaml
pipeline:
  - host                                  # the host's own files
  - crm.main
  - timetrack.trackable: {types: [ticket, project]}
  - approvals.workflow: {type: ticket, steps: 2}
  - approvals.notify: {type: ticket}
  - overrides                             # host overrides, normally last
```

Without `pipeline:`, the default is: `host`, then each package's `main`
entrypoint in `packages.yaml` order, then `overrides`.

A step that writes a path an earlier step also wrote is reported, not refused.
The operator resolves it by ordering, or with an override.

### 12.3 Entrypoints

A package declares entrypoints in its manifest, each with typed parameters, so
the CLI can validate and prompt:

```yaml
entrypoints:
  main:
    description: Approvals on the given types, with notifications.
    params:
      types: {type: entity-types}
  workflow:
    params:
      type:  {type: entity-type}
      steps: {type: integer, default: 1}
  notify:
    params:
      type:  {type: entity-type}
```

`main` normally calls the smaller entrypoints in a sensible order. An operator
who needs to interleave packages lists the smaller ones instead.

An entrypoint is a Lua function `(config, params)` that mutates the config copy
it is given. It runs in a pure sandbox: no `rela` data access, no `http`, `ai`,
`mail` or `crypto`, no clock or randomness, with an instruction and memory
budget. It runs on every config load, so it must be deterministic. A library of
helpers (find types, add a property, add a state or transition) keeps
entrypoints short and shields them from key renames.

### 12.4 Judging each step

After each step the engine diffs the tree with the previous snapshot.
`configedit.CheckEdit` already does this for Configure: it reports added,
changed, removed and reordered paths, and matches list items by identity. Each
step's delta is then classified:
- changes to `editable` keys, and additions anywhere: declarative;
- code, triggers, grants, webhooks: capability items needing approval;
- removing or loosening a `protective` key: refused unless the operator
approves that path explicitly.

The lock records, per step, the entrypoint digest, the parameters and the digest
of its delta's capability items. A load whose step produces a new capability
item stops and asks for approval. A delta that changes only editable keys
passes.

### 12.5 Assertions on deltas

Two kinds, both checked on every load:
- **Author assertions** in the manifest, per entrypoint: which paths it may
touch and which it never touches (`touches:`, `never:`). This replaces the
separate capability declaration: declared equals detected becomes an assertion
on the delta.
- **Operator assertions** in the project: for example "after the pipeline,
`ticket` still has the guard on `approve`", or a recorded snapshot of a step's
delta. A snapshot makes an upgrade reviewable: a changed delta fails until the
operator accepts it.

### 12.6 Tooling

- `rela config steps`: each step with a summary (`+12 ~3 -0`) and its
capability classes.
- `rela config diff <step>`: the delta of one step.
- `rela config blame <path>`: every step that wrote the path, in order.
- `rela config build --until <step>`: the tree as it was after a step.
- `rela config conflicts`: paths written by more than one step.
- `rela config snapshot` / `rela config check`: record and verify deltas.

### 12.7 Hygiene

Not enforced. `rela package lint` warns when an entrypoint adds names outside
its namespace, and blame shows who added every name.

### 12.8 Everything is a step

Decided: there are no static package files that join by themselves. Every
package contributes only through entrypoints, and every package has a `main`.
The files in a package are data its entrypoints read.

The simplest package is its YAML files plus this `main.lua`, which `rela package
new` generates:

```lua
return function(config, params)
  config:merge_package_files()   -- schema.yaml, app.yaml, acl.yaml, ...
end
```

`merge_package_files` applies the default join rules of 11.3: it adds the
package's named items and reports, through the step's delta, anything it would
overwrite. An author who later needs more edits this same function, so a simple
package grows into a complex one without changing shape.

Consequences:
- **Lua is not itself a capability.** The entrypoint always runs in the
pure sandbox, with read access to its own package files only. What needs
approval is decided by the delta, as in 12.4. A package whose `main` only merges
declarative files needs no approval, even though it is Lua. Scripts, `command:`
keys and the like that the delta adds to the config are the code that needs
approval.
- **Inspect runs the pipeline.** `rela package inspect` runs the package's
`main` against the current project, or an empty one, and shows the delta. There
is no separate static analysis to keep in sync.
- **Starter mode is a flattened pipeline.** `rela init --from <package>`
runs the pipeline once and writes the final tree as plain host files. Linked
mode keeps the pipeline and reruns it on every load.
- **One mechanism for tooling.** Steps, diff, blame and assertions treat
every package the same way.

## 13. The Lua config API

### 13.1 Shape of an entrypoint

```lua
-- packages/approvals/entrypoints/workflow.lua
return function(config, params, pkg)
  local wf = config:workflow(params.type, "status"):own()
  wf:add_state("awaiting-approval", { after = "review" })
  wf:add_transition("review", "awaiting-approval", { label = "Request approval" })
  wf:add_transition("awaiting-approval", "done", {
    label = "Approve", guard = "approvals.approve",
  })
  wf:remove_transition("review", "done")

  config:role("approvals.approver"):grant_permission("approvals.approve")
  config:form(params.type):add_field("approved_by", { after = "status" })
end
```

Three arguments:
- `config`: the config data model (13.2) plus the helpers (13.4).
- `params`: the step's parameters, already validated against the
manifest (13.3).
- `pkg`: the package context: `pkg.name`, `pkg.version`, and
`pkg:read_yaml(path)` / `pkg:read_text(path)` for its own files only.

The function returns nothing. It mutates `config`. The engine diffs the result
against the snapshot before the step (12.4).

### 13.2 Raw tree access

`config.schema`, `config.app`, `config.acl`, `config.flows`, `config.schedules`
and `config.mail_templates` are the trees of 12.1, in the documented YAML shape:

```lua
local status = config.schema.entities.ticket.properties.status
status.description = "Where the ticket is."
config.app.lists["approvals.pending"] = { entity = "ticket", ... }
config.schema.entities.ticket.properties.legacy = nil   -- delete
```

The trees are proxies, not plain Lua tables, for three reasons:
- **Determinism.** `pairs` over a plain table has no fixed order, so two
servers could build different configs. Proxies iterate in document order.
- **Faithful types.** Plain tables cannot tell an empty list from an empty
map, or `1` from `1.0`. Proxies keep the YAML kind. New empty containers are
made with `config.list()` and `config.map()`.
- **Early errors.** A write to a path that a `never:` assertion forbids
fails at that line, with the Lua line in the error, instead of after the step.

Proxies support indexing, assignment, `nil` to delete, `pairs`, `ipairs`, `#`,
and `:append(v)`, `:insert(i, v)`, `:remove(i)`, `:keys()`, `:has(k)`.

Raw access is always allowed. It follows rela's current config shape, so it can
break when a config migration renames a key. Helpers are the stable surface.

### 13.3 Parameters

The manifest declares each parameter's type. The engine validates parameters
against the config as it is before the step, then passes plain Lua values:

| Type | Lua value | Checked |
| --- | --- | --- |
| `string`, `integer`, `boolean` | as is | type, `enum:` if given |
| `entity-type`, `entity-types` | name, list of names | exists at this point in the pipeline |
| `relation-type` | name | exists |
| `property` | `{type=, name=}` from `"ticket.status"` | exists |
| `role` | name | exists in `acl` |
| `list`, `map` of the above | table | each element |

A parameter error names the step, the parameter and the line in `packages.yaml`.

### 13.4 Helpers

Helpers return handles over parts of the tree. Each helper records an **intent**
(its name and arguments) next to the diff, so `config diff` and `blame` show
"approvals.workflow: add_state awaiting-approval" rather than raw paths alone.

**Merging**
- `config:merge_package_files(opts)`: the default `main` (12.8).
- `config:merge(kind, tree, { on_conflict = "error" | "keep" | "replace" })`.

**Schema**
- `config:types(filter)`: entity type names, with `filter` a function or
`{ has_property = "status", extends = "x" }`.
- `config:entity(name)` returns a handle with `:add_property(name, def)`,
`:set_property(name, patch)`, `:remove_property(name)`, `:property(name)`,
`:extends(abstract)`.
- `config:add_entity(name, def)`, `config:add_relation(name, def)`,
`config:add_type(name, def)` for custom types.

**Workflows**
- `config:workflow(entity, property)` returns a handle over the enum type
behind the property: `:states()`, `:transitions()`, `:add_state(name, { after =
, label = })`, `:add_transition(from, to, { label = , guard = , when = })`,
`:remove_transition(from, to)`, `:set_initial(state)`, `:rename_state(old,
new)`.
- A named enum type can be shared by several properties (`ticket_status`
is used twice in rela's own tickets project). Editing it changes all of them. So
a workflow handle on a shared type refuses edits until the author chooses:
  - `:own(new_name)`: copy the type and point only this property at the
copy (default name `<entity>_<property>`). If the property already has the type
to itself, `:own()` does nothing.
  - `:shared()`: edit the shared type on purpose.
- Removing or renaming a state that stored data may use changes the data
shape. The shape gate refuses it without a migration, as for any schema edit.
The helper says so in its intent, so `config diff` warns early.

**Access**
- `config:role(name)`: `:grant(type, verbs, { when = })`,
`:grant_permission(name)`, `:visible(type, fields, { when = })`. Creates the
role if it does not exist.

**UI**
- `config:form(name)`: `:add_field(prop, { after = , section = })`,
`:remove_field(prop)`.
- `config:list(name)`: `:add_column(prop, { after = })`.
- `config:entity_view(type)`: `:add_panel(def)`.
- `config:navigation(space)`: `:add_entry(def, { group = , after = })`.

**Flows**
- `config:add_trigger(def)`, `config:trigger(name)`: `:remove()`.

**Diagnostics**
- `config:warn(msg)`: shown in `config steps` and on load.
- `config:fail(msg)`: stops the step and the load with `msg`.
- Lua `error` and `assert` do the same, with the Lua line.

### 13.5 Errors and positions

Every error names the step, the entrypoint file and line, and the config path. A
node an entrypoint created carries that step as its source, so validation errors
on generated config point to the step that wrote it, and `blame` can show it.
This extends the `source` position that included schema files already carry.

### 13.6 Versioning

The manifest declares `config_api: 1`. That is the version of the helpers, and
rela keeps old versions working as long as it can. Raw tree access follows the
current config shape and the manifest's `rela:` range. A package that relies on
raw access should state a narrow range.

Decided: helpers are the only stable surface. Raw access stays allowed but is
not versioned; rela does not migrate a package's view of the tree. `rela package
lint` lists the raw paths a package touches, so an author can see what a config
change could break, and the release notes of a config migration name the paths
it renames.

### 13.7 Testing a package

`rela package test` runs Lua tests in `tests/`, with fixtures:

```lua
local host = fixture("tickets-small")          -- tests/fixtures/tickets-small/
local delta = expand(host, "workflow", { type = "ticket" })

assert(delta:only_under("schema.types", "app.forms.ticket", "acl.roles"))
assert(delta:added("schema.types.ticket_status.transitions[review->awaiting-approval]"))
snapshot(delta)                                -- tests/snapshots/workflow.yaml
```

`expand` runs one entrypoint against a fixture and returns its delta. `snapshot`
compares the delta with a recorded file, as operator snapshots do in 12.5.

## 14. Reference and example data are package migrations

Decided: a package ships data only as data migrations in
`packages/<ns>/migrations/`, recorded as `<ns>/<file name>` (11.6). There is no
separate data import and no `data/` folder. This replaces the `examples:` key of
section 5, the `reference:` idea from the use cases, and the raw import of
`--examples` in section 7.

Why this fits: data migrations already run once per store, by name and in
timestamp order. Only an operator command runs them, never a served surface.
They write raw to the store, so no trigger fires. They are audited under a
system principal, with version capture on postgres. An upgrade of a reference
set (Annex A 2013 to 2022: add, map, retire) is a migration by nature.

### 14.1 New step: `upsert_entities`

A declarative step that creates or updates entities and their relations from a
data file in the package:

```yaml
steps:
  - upsert_entities:
      file: data/annex-a-2022.yaml       # rows: id, type, properties, body, relations
```

It needs no code approval. A `lua` step stays a capability item.

### 14.2 Compare-and-set protects user edits

An update states the value it expects to replace:

```yaml
  - upsert_entities:
      rows:
        - id: isms-a-5-1
          set:
            title: { from: "Policies for information security", to: "Information security policies" }
```

If the stored value is no longer `from`, the field is skipped and listed in the
run report. User edits survive, and the operator sees where the data has
diverged from the package. Creating a row whose id already exists, or retiring a
row the user has changed, is reported the same way.

### 14.3 Baseline for fresh installs

A package may ship `migrations/baseline-<version>.yaml`: a snapshot that stands
for every package migration up to that version. It is used only when none of
those migrations have run in the store, and it marks them as applied. A fresh
install of version 5 then runs one file, not five.

### 14.4 Stable ids

Reference types use the existing `id_type: manual`. Ids allow letters, digits,
`_` and `-`, but no dots and no `--`. So package ids take the form `<ns>-<local
id>`, for example `isms-a-5-1`. Lint warns about ids without the prefix. Later
migrations find rows by these ids.

### 14.5 Example data

Example data is an optional migration, marked in its file:

```yaml
optional: examples
```

It runs only when the operator asks (`rela migrate data --with examples` or
`rela package add --examples`). Example rows are not upgraded later, because the
user is expected to change or delete them.

### 14.6 Removal

`rela package remove --drop-data` writes a host migration with `drop_entities`
and `drop_relations` for the package's types. The operator runs it like any
migration.

## 15. Dependencies

### 15.1 Declaring them

```yaml
# packages/gdpr/rela-package.yaml
requires:
  - package: core
    source: git+https://github.com/example/rela-core
    version: ^1.3
exports:                         # optional: names other packages may rely on
  types: [gdpr.processing, gdpr.processor]
  relations: [gdpr.processes]
  roles: [gdpr.dpo]
host:
  types:
    person: { default: core.person }
```

A requirement always names a source. There is no global registry, so a bare name
can never be resolved to someone else's package (no dependency confusion).

### 15.2 Resolution: one version per namespace, minimal version selection

A project has exactly one copy of each namespace. Resolution follows Go's
minimal version selection: for each package, take the highest of the minimum
versions that anyone requires, within one major version.
- It is deterministic and needs no solver.
- It never picks a newer version than someone asked for, so nothing
changes until an operator runs `upgrade`.
- Two requirements on different major versions of one package are an
error that names both requirers. A major version cannot sit beside another,
because both would claim the same namespace and data.
- Two requirements of one namespace from different sources are an error.

A diamond (`isms` and `gdpr` both require `core`) resolves to one `core`.

### 15.3 Adding and listing

`rela package add gdpr` resolves the graph, then shows one report for every
package it adds or upgrades, with each package's steps, deltas and capability
items. Packages pulled in only as requirements are written to `packages.yaml`
marked `indirect: true`, so the operator sees the whole set. Approvals stay per
package and per item; a requirement gets no approval from the package that
pulled it in.

`replace:` in `packages.yaml` points a namespace at another source, such as a
fork, a private mirror or a local directory during development:

```yaml
replace:
  core: ../rela-core
```

### 15.4 Step order

A requirement means "after the required package's `main`". An entrypoint can
name other steps it needs with `after: [core.contacts]`. The default pipeline is
a topological sort of these constraints, with `packages.yaml` order breaking
ties. An explicit `pipeline:` that breaks a constraint is an error naming both
steps. Anything else may be interleaved freely.

### 15.5 Migration order

Pending migrations run in package dependency order, then in timestamp order
within each package, then the host's pending migrations. A package's migrations
may rely on rows that its requirements' migrations create. They may not rely on
host data; that needs a binding, resolved in the config, not in the data.

### 15.6 Exports and compatibility

`exports:` is optional. When present:
- a dependent that uses a non-exported name gets a lint warning;
- removing or renaming an exported name in a minor version is a lint
error (11.9);
- `upgrade` checks every dependent against the new version's exports and
reports what would break before writing anything.

### 15.7 Removal

`rela package remove core` is refused while another package requires it.
Removing the last package that required an indirect package offers to remove
that package too.

## 16. Threat model (consolidated)

Assets: stored entities and relations, entity existence, the ACL policy, the
integrity of the running config, the operator's machine during CLI commands, and
server availability.

Actors: a package author (untrusted), a network attacker between the CLI and a
package source, a project member with write access to the project repository,
and the operator (trusted, approves).

| # | Threat | Where | Control |
| --- | --- | --- | --- |
| T1 | Package code runs during inspect, add or upgrade | CLI | Entrypoints run only in the pure sandbox: no `rela` data API, no `http`, `ai`, `mail`, `crypto`, no `os`/`io`, no clock or randomness. Migrations never run on add or upgrade. Git hooks, submodules, LFS and filters are off. |
| T2 | Entrypoint exhausts CPU or memory on every load | server, CLI | Instruction and memory budget per step; a step over budget fails the load with its name. |
| T3 | Entrypoint output differs between servers | server | Proxies iterate in document order; no nondeterministic inputs; the lock records each step's delta digest, and a mismatch fails the load. |
| T4 | Code or a privilege change hidden in config | load | Every step delta is classified with the `configedit` allowlist (fail closed on unknown keys). Code keys, triggers, grants, webhooks are capability items that need approval. Removing or loosening a protective key needs per-path approval. |
| T5 | Manifest understates what a package does | inspect, load | Author assertions (`touches:`, `never:`) are checked against the real delta; a mismatch is an error. Approval is of the delta, not of the manifest. |
| T6 | Vendored files edited after approval | load | Load recomputes the tree digest and capability items against the lock; any difference stops the load. |
| T7 | Upgrade or host change adds a capability silently | load, upgrade | Approvals are per item with a digest; a new item stops the load until approved. |
| T8 | Package widens access to host data | load | A delta that grants on host types or adds triggers on them is a capability item, listed separately. Role assignment to users stays with the host. |
| T9 | Package data overwrites user data | migrate | Package data is written only by operator-run migrations; updates are compare-and-set; drops are explicit host migrations. |
| T10 | Path traversal or symlinks in a package | fetch, read | Paths confined to the package root; symlinks rejected; tarball entries checked; `pkg:read_*` cannot leave the package. |
| T11 | Dependency confusion or substituted source | resolve, fetch | Every requirement names its source; one source per namespace; the lock pins commit and digest; a moved tag fails. |
| T12 | Resource bombs in package files | fetch, load | Limits on file count, file size, YAML depth and data rows. |
| T13 | Secrets in a package | inspect | Packages cannot contain `.rela/`; deployment files are refused; settings that scripts need are declared, and values live in the host. |
| T14 | Server fetches or installs at runtime | server | No server endpoint fetches, adds or upgrades packages; only the CLI does. |

Phase 1 touches only T2 to T4 (the pipeline runs host config only, no package
code): it must keep loading identical to today when the host is the only step,
and it must not add a served write path.

## 17. Design review outcome (2026-12-16)

These resolutions win over earlier sections where they conflict.

1. **The config data model is a virtual file set**, not a merged tree:
project-relative path to bytes, taken before include resolution, with a tree
parsed only on demand. A package adds its schema as a virtual include with
`namespace:`, so the existing qualifier does the work. Non-YAML files (scripts)
live in the same set. (Replaces 12.1.)
2. **Unchanged files are served as their original bytes.** A file is
parsed only when a step or a tool asks for its tree. Host-only loading never
calls the stricter `FromYAML` (which refuses anchors and `<<`).
3. **One read seam.** Every config read goes through one pipeline result
per generation. Direct `acl.LoadPolicy` and `metamodel.Load*` callers move to
the seam; the rest are pinned by an archguard allowlist with a reason each.
Otherwise `who-can`, `validate` and `migrate gen` would judge different config
than the server enforces.
4. **One result per generation** (boot, Configure swap, tenant open). An
`app.yaml` hot reload reruns the pipeline and publishes only if every non-app
output is byte-equal; otherwise it reports a config error.
5. **One differ.** The Configure checker becomes a walker that emits every
change with its class; `CheckEdit` filters it. List items pair by read origin,
falling back to identity keys. Lives in a leaf package `internal/configtree`
that both Configure and the pipeline import.
6. **acl, schedules and mail templates are wholly capability** until they
get allowlists.
7. **Declarative means editable keys only.** An addition of a locked key is
a capability. (Corrects 12.4.)
8. **Steps have a trust level.** `host` and `overrides` are trusted and only
reported. Package steps are gated, and also get the trigger-ACL check and the
capture check per step. Removing host items or loosening host validations is a
capability.
9. **The lock pins capability items only**, not whole-delta digests.
Determinism is checked by running each step twice in `package verify` and CI.
(Corrects T3.)
10. **Sandbox limits are what gopher-lua can enforce:** a generous wall
timeout, proxy caps on node count, string size and depth, and the process memory
limit. No `math.random`, no `print`. A timeout can make replicas disagree; that
is accepted and documented. (Corrects T2, 12.3.)
11. **Package migrations need their own naming, state and scoped shape
projections.** Designed at the start of phase 4. (Corrects 11.6, 15.5.)
12. **Configure edits the host step only**, validates the pipeline output,
and folds the pipeline input digests into its version token.
13. Package script paths are virtual paths `packages/<ns>/scripts/...`.
14. Blame derives from per-step change lists; paths use identity keys
where they exist and mark positional indexes.

### Phase 1, revised

1. Extract `internal/configtree` (tree, allowlist, a full differ;
`CheckEdit` as a filter). Existing Configure tests unchanged.
2. `internal/configpipe`: virtual file set, `Step`, `HostStep`, `Run`,
`Result` with per-step changes and a snapshot `config.Loader`.
3. Hook in `appbuild.prepare()`: the pipeline result becomes the project
config loader on every backend.
4. Move direct config readers onto the seam; archguard allowlist.
5. `rela config steps`, `diff`, `blame`: read-only CLI.
6. Golden identity tests: with the host as the only step, served bytes and
the loaded metamodel, policy, app config, flows and schedules are equal to today
on each backend.
