---
id: TKT-B6G5IKH
type: ticket
title: Configure on the SQLite and memory builds
kind: enhancement
priority: medium
effort: m
status: done
---

## Description

`--config-editing` refused every build but the filesystem build. On SQLite and
memory a save now re-assembles over the open store, and the editor writes each
file where it is read from: the project directory or the `project_files` table.
Postgres stays refused. Design and threat model:
`docs/architecture/configure-storage.md`.
