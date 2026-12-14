---
id: PLAN-CXY6PP1
type: planning-checklist
title: 'Planning: Proposal write mode in policy'
started: "2026-12-13"
completed: "2026-12-13"
status: done
---

## Understanding

- [x] Problem/requirements clearly understood
- [x] Scope defined (what's in/out documented below)
- [x] Acceptance criteria documented with specific test scenarios

**Scope:**

In: a compiled write mode, how each edge gets it, and the refusal of every live
write in that mode. Out: recording a write as a proposal (TKT-VZWBK1G), the
changeset HTTP API (TKT-45J3MAF) and the review UI (TKT-31MK2KR).

**Default switch is deferred.** The decision says schedules with the `ai`
capability propose by default. Until a proposal can be recorded and reviewed,
that default would stop every AI schedule from writing at all. This ticket ships
the explicit setting; TKT-31MK2KR flips the default once review works end to
end. Until TKT-VZWBK1G lands, proposal mode means "no writes at all".

**Acceptance Criteria:**

1. A client whose baseline says `writes: propose` writes nothing live through any HTTP route, MCP tool, script or webhook. Test: every method on every route, every refused tool, every writing Lua binding.
2. No scope, parameter or header returns such a client to live. Test: a scope grant with `writes:` does not load; a token with a scope still proposes.
3. A scheduled task with `writes: propose` runs its script in that mode, also after a change of `schedules.yaml` while the run is queued.
4. `rela mcp --propose` refuses every writing tool.
5. Each refused attempt leaves one `denied-write` row and changes nothing.
6. `rela acl audit` and `rela acl map` show who proposes.
7. A live principal behaves as before.

## Research

- [x] For larger features: run `/research` to create a structured research doc
- [x] Searched for existing libraries that solve this problem
- [x] Checked codebase for similar patterns or reusable code
- [x] Looked for reference implementations in other projects
- [x] Reviewed relevant rela concepts for prior art

**Research Doc:** RES-AYRDB5E, decision DEC-IVGE7QW.

**Existing Solutions:** No library applies; this is a rule inside rela's own
policy engine. The mode follows three patterns in the code: the client ceiling
that compiles at load (`internal/acl/ceilingcompile.go`), the per-call Lua
wrapper (`internal/lua/instant.go`), and the `unmatched_principal` check in
`Request.AuthorizeWrite`.

## Approach

- [x] Technical approach chosen and documented
- [x] Approach builds on existing patterns (not reinventing)
- [x] Alternatives considered (document why rejected)
- [x] Dependencies identified (packages, APIs, types)

**Technical Approach:**

#### One mode, on the context, that can only tighten

New leaf package `internal/writemode`:

- `Mode`: `Live` (zero value) and `Propose`.
- `With(ctx, Mode)`: `Propose` sets it; `Live` never clears it. There is no
function that returns a ctx to live.
- `From(ctx)`, and `Refuse(ctx, what) error`: nil when live, else a
`*RefusedError` naming the mode and the refused operation.

The ctx value exists because stdio MCP and projects without an `acl.yaml` run on
`NopACL`, where no Request exists. With a policy the mode is also compiled into
the Request's ceiling, so a Request opened without `WithRequest` (the policy
map, the watcher) still has it. `acl.WriteModeOf(req)` reads it.

#### The seam for proposing

`acl.AuthorizeProposal(ctx, a, req)` answers "would this principal be allowed to
write this live, were it not in proposal mode": identity, unmatched-principal
rule, ceiling and grants, without the mode check. `rela acl map` is its first
caller; TKT-VZWBK1G is the next. `Request.authorizeWrite` stays free of the mode
check, so that function needs no way to turn a proposing ctx back to live.

#### Where it is set (the request edge)

| Edge | Source |
|---|---|
| HTTP, remote MCP, webhooks, jobs | `client_baselines.<name>.writes: propose`, compiled in `ceilingFor`. `acl.WithRequest`, the one function that attaches a Request, also sets the mode |
| Scheduled task | `writes: live|propose` on the task in `schedules.yaml`, set in `runTaskJob` and `runChildJob`. A plain task carries it in its job payload and the worker takes the stricter of the payload and the current config; an unknown value proposes, and so does a missing one when the task is gone. A `for_each` child carries the mode in its payload too |
| Stdio MCP | `rela mcp --propose` |

`writes:` is a field of `ClientBaseline`, not of `Restriction`, so a scope grant
cannot carry it: no token scope can return a client to live. Both blocks now
reject unknown keys, as the field grants do; today a misspelled `write: propose`
loads silently and the client writes live. Any value but `live` or `propose` is
a load error. `writes: propose` on a task that runs no script (capture,
subscription, remote) is a load error.

#### Where it refuses (fail closed, deny by default)

1. **HTTP**: middleware right after `attachACLRequest` refuses every request
whose method is not GET, HEAD, OPTIONS, PROPFIND or REPORT with 403
`proposal_mode`. Four exact routes pass: `POST /api/v1/_mcp` (gated per tool),
`PUT /_events/{id}/subscriptions`, `POST /_reconcile`, and the entity-collection
create with `dry_run=true`. The match is on method and route with the handler's
own predicate, never on the query alone: `POST /api/command/x?dry_run=true` runs
the command. CalDAV is inside `/api/` and needs nothing extra. `POST
/hooks/{id}` is outside: it checks the mode after its own bind. The IdP webhook
relies on layers 4 and 5.
2. **MCP**: `addTool`, the one registration function, refuses a call to a tool
that is not in a `readOnlyTools` set. A new tool is refused until classified.
3. **Lua**: a second per-call wrapper in `lua/writemode.go` guards a list: attach,
detach, render, piles add and remove, records, version tags and `write_file`.
Entity and relation writes, also through `bypass_acl`, reach the manager, which
refuses and audits them. This covers scheduled scripts, actions, and the writer
runtime behind GET documents (sourcehaven-bv/rela#404). `http.*` in proposal
mode uses the strict HTTP policy, which refuses loopback and private addresses:
rela's own webhook endpoint and a header-identity server accept a local call as
someone else.
4. **ACL**: `Request.AuthorizeWrite`, `AuthorizePreRoleWrite` and `NopACL.AuthorizeWrite`
deny with `RuleKind: write-mode`. This covers callers that ask the ACL directly:
attachments, leases, records, the collab relay (a GET websocket) and the
`_actions` affordances, which then show no live write.
5. **entitymanager**: `authorizeAndAudit` refuses first, before its cascade and
`bypass_acl` skips, and `authorizeCopy` refuses before its guard-permission
shortcut and after the source read check. An affordance probe is refused without
an audit row. Cascade writes need no check of their own: the triggering write
was refused.

Layers 1 to 3 are the edge. Layers 4 and 5 catch a path added later that forgets
its edge.

Every refusal of an attempt writes one `denied-write` row with rule kind
`write-mode`, at the layer that refuses first.

**Provisioning.** A proposing principal is never lazily provisioned, because the
stub create would inherit the mode. A proposer needs its user entity beforehand;
the IdP webhook creates it. Documented.

This is not the runtime deny that `acl-ceiling.md` forbids. That rule protects
read evaluation and per-row grants, which stay pure allowlists and unchanged.
The mode is one bit fixed when the policy loads, checked where
`unmatched_principal` is already checked.

`mail.send`, `http.*` and `rela.oauth` stay available. They reach outside the
graph and need a capability the operator grants per script.

Channel messages, read marks, next-action state, piles and leases are refused
too. The requirement says every write path.

#### Reporting

`rela acl audit` lists, as information, each baseline and each schedule that
proposes. `Narrows()` counts `writes: propose`, so such a baseline is not
reported as inert. `rela acl map --as <type>` keeps its routes, which answer
what the client may propose, and adds `writes: propose`.

The server warns at startup when a baseline proposes and no JWT gate is wired:
header identities have no verified type, so no baseline applies. The audit flags
a schedule that has both `writes: propose` and `http`.

**Alternatives:** A mode on the Request alone was rejected, because stdio MCP
and projects without a policy have no Request. A check per tool was rejected,
because a new tool would write live until someone remembered it.

**Files to modify:** `internal/writemode` (new), `internal/acl`,
`internal/aclmap`, `internal/aclaudit`, `internal/audit`,
`internal/entitymanager`, `internal/lua`, `internal/mcp`, `internal/httpapi`,
`internal/scheduler`, `internal/cli`, `internal/appbuild`.

## Security Considerations

- [x] Input sources identified (user input, config, external APIs)
- [x] Input validation approach defined (allowlist preferred over blocklist)
- [x] Security-sensitive operations identified (file access, auth, crypto)
- [x] Error handling doesn't leak sensitive information

**Input Sources & Validation:** `acl.yaml` and `schedules.yaml`. Only `live` and
`propose` load; an unknown key in a baseline or scope grant is an error. A queue
payload with an unknown mode proposes.

**Security-Sensitive Operations:**

Assets: the live graph, side stores, and the claim that a reviewer saw every AI
write. Attacker: an AI client or script that follows injected instructions, with
valid credentials.

| Threat | Measure |
|---|---|
| Picks a tool or route that writes live | Deny by default at each edge, plus ACL and manager |
| Asks for live mode per call | No parameter, header or scope; `With` only tightens |
| Gains live writes through a token scope | `writes:` is not part of a scope grant |
| Uses `bypass_acl` or a guarded copy | Manager checks the mode before both shortcuts |
| Defers the write to a job that lacks the mode | Nothing it may call enqueues; the task job carries the mode, and an unknown value proposes |
| Operator misspells the key | Unknown keys in a baseline or scope grant are a load error |
| Writes through a GET (documents, collab) | Lua wrapper; ACL denial in `mayUpdate` |
| Writes project files | `write_file`, `_conflicts/resolve` and git sync refused |
| Sends an unknown principal_type to miss the baseline | Same exposure as every ceiling; the type is a verified claim. Unchanged |
| Starts a command that calls the CLI | `/api/command/` and `run_action` refused. Left over: opening a document with a `command:` runs the command the operator configured, and writes the document cache |
| Calls rela's own HTTP API from a script with `http` | Strict policy refuses loopback and private addresses. Residual: rela's public address, where a webhook needs no token. Flagged by the audit and documented |

Errors name the mode and the operation, never a value.

## Test Plan

- [x] Test scenarios documented for each acceptance criterion
- [x] Edge cases identified and documented
- [x] Negative test cases defined (invalid input, error conditions)
- [x] Integration test approach defined (not just unit tests)

**Test Scenarios:**

- `writemode`: tighten-only, refusal text.
- HTTP: the route probe table behind `router_walk_test.go` runs every
method as a proposing client and expects 403 `proposal_mode`, or a listed read.
- MCP: every name in `knownToolNames` is classified; each non-read tool refuses.
- Lua: walk every table of a writer runtime with all dependencies and
capabilities wired, nested tables and the `bypass_acl` handle included. Every
function must be classified as read, external or refusing, and each refusing one
is called and must refuse.
- Side effects: every GET probe runs as a proposing client and leaves the store
unchanged.
- `?dry_run=true` on every unsafe probe is refused except the collection create.
- entitymanager: every exported mutating method, the elevated handle and a
guarded copy refuse, change nothing, and write one `denied-write` row.
- Policy: parse, bad value, scope grant with `writes:` refused, `WithRequest`
sets the mode, webhook and job rebind.
- Scheduler: the mode reaches the script; `for_each` children; load errors.
- A live principal's behaviour is unchanged: the existing suites.

**Edge Cases:** `?dry_run=true` on a route that ignores it; a task that is
removed while its run is queued; a baseline that only sets `writes:`; a missing
copy source, which still reads as missing.

**Negative Tests:** A bad value, a misspelled key, `writes:` on a scope grant
and `writes: propose` on a task without a script do not load.

## Risk Assessment

- [x] Technical risks assessed with mitigations
- [x] Security risks assessed (see Security Considerations)
- [x] Effort estimated (xs/s/m/l/xl)

**Risks:** A new write path could miss the mode. Three tests fail on an
unclassified route, tool or binding, and the ACL and the manager refuse below
them. A policy with an unknown key in a baseline no longer loads after an
upgrade; the error names the key. Effort: m.

## Documentation Planning

- [x] User-facing docs identified (skip if internal refactor)
- [x] Docs-checklist will be created when entering implementation

**Documentation Impact:** acl-security, acl-overview, scheduled-tasks,
mcp-server, cli-reference, and the `acl-ceiling` rule.

## Design Review

- [x] Run `/design-review` before starting implementation
- [x] All critical/significant findings addressed in plan

**Design Review Findings:** an architecture review and a security review ran
before the code. Their findings are the review responses linked to the ticket.
