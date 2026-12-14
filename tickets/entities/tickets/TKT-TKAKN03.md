---
id: TKT-TKAKN03
type: ticket
title: Proposal write mode in policy
kind: enhancement
priority: high
effort: m
started: "2026-12-13"
completed: "2026-12-13"
status: done
---

## Description

Compile a write mode at load, not a runtime deny (acl-ceiling rule).

- `writes: propose` on a `client_baselines` entry.
- `writes: live|propose` on a scheduled task. The default is live. The defaults for AI-capable tasks and the agent baseline change in TKT-31MK2KR, once a proposal can be stored and reviewed.
- Stdio MCP writes live; `--propose` opts in.
- A principal in proposal mode has no per-call way to write live.
- `rela acl audit` reports which principals and schedules propose.

See DEC-IVGE7QW.

## Security requirement (sourcehaven-bv/rela#351)

Every write path that a principal in proposal mode reaches and that does not
record into a changeset is refused, fail closed. This covers at least
comment-suggestion accept (`accept_comment_suggestion` and its HTTP route),
attachment upload and delete, `convert_entity`, `run_action` with `apply: auto`,
copies, rename, piles and leases writes that touch entities, and any write path
added later. The refusal is decided from the compiled write mode at the request
edge, not per tool, and a test lists every write tool and route and asserts it
either proposes or refuses. This ticket refuses; TKT-VZWBK1G adds proposing.

The requirement covers the Lua write bindings as well as tools and routes. A
scheduled script has no request edge, and `rela.attach_file`, `attach_render`,
`piles`, `append_records`, `tag_version` and `untag_version` do not go through
`lua.Mutator`. Each of them proposes or refuses in proposal mode, and the test
lists every write binding next to every write tool and route
(sourcehaven-bv/rela#404).
