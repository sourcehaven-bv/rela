---
id: TKT-TKAKN03
type: ticket
title: Proposal write mode in policy
kind: enhancement
priority: high
effort: m
status: backlog
---

## Description

Compile a write mode at load, not a runtime deny (acl-ceiling rule).

- `writes: propose` on a `client_baselines` entry; the default config sets it for the agent baseline.
- A scheduled script that declares the `ai` capability proposes by default; `schedules.yaml` can override either way. Plain scheduled scripts write live.
- Stdio MCP writes live; `--propose` opts in.
- A principal in proposal mode has no per-call way to write live.
- `rela acl audit` reports which principals and schedules propose.

See DEC-IVGE7QW.
