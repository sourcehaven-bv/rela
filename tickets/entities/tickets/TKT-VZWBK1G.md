---
id: TKT-VZWBK1G
type: ticket
title: Proposing writer for MCP and Lua
kind: enhancement
priority: high
effort: l
started: "2026-12-13"
completed: "2026-12-14"
status: done
---

## Description

- A proposing writer, wired at the composition root, implementing the consumer-side interfaces MCP (`mcp.EntityWriter`) and Lua (`lua.Mutator`) write through. It records ops in the open changeset instead of writing.
- One changeset per script run; for MCP one per session unless the client names one.
- Tool results say the write was proposed and return the changeset id and any validation warnings.
- MCP tools to show, submit and withdraw a changeset.

## Security requirement (sourcehaven-bv/rela#351)

Every write path that a principal in proposal mode reaches and that does not
record into a changeset is refused, fail closed. This covers at least
comment-suggestion accept (`accept_comment_suggestion` and its HTTP route),
attachment upload and delete, `convert_entity`, `run_action` with `apply: auto`,
copies, rename, piles and leases writes that touch entities, and any write path
added later. The refusal is decided from the compiled write mode at the request
edge, not per tool, and a test lists every write tool and route and asserts it
either proposes or refuses.

The requirement covers the Lua write bindings as well as tools and routes. A
scheduled script has no request edge, and `rela.attach_file`, `attach_render`,
`piles`, `append_records`, `tag_version` and `untag_version` do not go through
`lua.Mutator`. Each of them proposes or refuses in proposal mode, and the test
lists every write binding next to every write tool and route
(sourcehaven-bv/rela#404).

## Requirements from the design of TKT-DIQO7D9

- `Plan` writes no audit record. The proposing writer records a refused proposal as `denied-write`, marked as a proposal, and limits the rate of proposals.
- When `Append` reports that an id is taken, the writer plans the create again.
- The base version of a delete is never sent to the client.

## Requirements from the code review of TKT-DIQO7D9

- After `Append`, check that the generated id is still free in the entity
store. If a live create took it, withdraw the op and plan again.
- Copy `ChangeOp.Generated` to `proposals.Op.Generated`. Only such ids are
reserved.
- Check the size limits of the changeset store on an op before `Plan` runs.
