---
id: TKT-I38VRBP
type: ticket
title: 'Model packages 1: config pipeline core'
kind: enhancement
priority: medium
effort: l
started: "2026-12-16"
completed: "2026-12-16"
status: done
description: Build the config as an ordered pipeline of steps over the config data model, with a per-step diff, classification and provenance; the host is the only step
---

## Description

Phase 1 of FEAT-39K5JBN. See the feature for the design.

- The config data model: one tree per file kind (schema, app, acl, flows, schedules, mail templates) after includes are merged.
- A step runner that applies an ordered list of steps to a copy of the model and keeps a snapshot after each step.
- Per-step diff and classification with the Configure allowlist; provenance per path.
- `rela config steps`, `rela config diff <step>`, `rela config blame <path>`.
- The host is the only step. Loading must stay identical to today.

## Acceptance criteria

- With only the host step, every backend loads exactly the config it loads today.
- `rela config steps` lists the host step with a change summary.
- `rela config diff host` shows every path the host step adds, classified editable, locked or protective.
- `rela config blame <path>` names the step that wrote the path.
- No new served write path.
