---
id: TKT-62JO4S3
type: ticket
title: 'Add rela migrate diff: schema diff against a git ref'
kind: enhancement
priority: medium
effort: m
started: "2026-11-29"
completed: "2026-11-29"
status: done
---

## Description

Add `rela migrate diff [--ref REF] [--write]`. It loads `schema.yaml` (with
includes) as it was at a git ref (default `HEAD`), compares its shape projection
with the working-tree schema through `metamodel.CompareShapes`, and lists added,
removed and changed entity types, properties, relation types and named enums by
tier. When the diff holds drift or needs-migration deltas (rename, removed or
retyped property), `--write` drafts a migration under `migrations/` through the
existing `datamigration.Generate`, with the ref's shape as `from_projection`.
Without `--write` it suggests re-running with `--write` when the change needs a migration.

Idea from database schema-diff tools: see a schema change before commit and turn it into
a reviewed migration.

## Approach

- `internal/git`: read-only `TreeFS(root, ref)` that serves files from the commit tree as a `storage.FS` (reads only; writes return `storage.ErrReadOnly`). Paths are resolved relative to the repository root, so a project in a subdirectory (`tickets/`) works.
- CLI loads the ref schema with `metamodel.LoadWithoutMigrationCheck` (an old ref may predate current config syntax).
- Reuse `Generate`; refuse to overwrite; warn when the ref shape differs from the store's recorded shape, since the gate resolves migrations against the recorded shape.
- Read-only apart from `--write`; from the store it reads only the recorded shape.
