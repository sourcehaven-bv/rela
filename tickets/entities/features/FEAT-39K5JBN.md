---
id: FEAT-39K5JBN
type: feature
title: Model packages
summary: Share a domain model as one package; inspect and add it without running code
description: A package bundles schema, screens, roles, automations and data; a config pipeline applies it and classifies every change for approval
status: proposed
---

## Goal

A model author publishes a domain model (schema, screens, access roles,
automations, reference and example data, docs) as one package. Another person
inspects it, sees exactly what it can do, and adds it to a project without
anything running. Requested in GitHub issue 390.

## Design

- Building the config is an ordered pipeline of steps. The host's own files
are the first step. Every package contributes through Lua entrypoints that
mutate a copy of the config data model (the documented YAML shape of schema,
app, acl, flows, schedules and mail templates).
- Each step's delta is diffed and classified with the Configure allowlist.
Code, triggers, grants and webhooks are capability items that the operator
approves per item. Approval is enforced on every load.
- Entrypoints run in a pure sandbox: no data access, no network, no clock,
with a budget. Installing never runs package code that touches data.
- Packages ship data only as data migrations: a declarative upsert step
with compare-and-set, baselines and optional example data.
- Linked packages are vendored under `packages/<ns>/`, declared in
`packages.yaml` and pinned in `packages.lock`. Dependencies resolve by minimal
version selection, one version per namespace.
- Tooling shows what each step does: `rela config steps`, `diff`, `blame`.

## Phases

1. Config pipeline core, with the host as the only step.
2. Package format, sandboxed entrypoints, `package new`, `inspect`,
`init --from`.
3. Linked mode: `packages.yaml`, lock, vendoring, approvals on load.
4. Package data: `upsert_entities`, compare-and-set, baselines.
5. Dependencies, upgrade and exports.
6. Package tests, snapshots and operator assertions.
