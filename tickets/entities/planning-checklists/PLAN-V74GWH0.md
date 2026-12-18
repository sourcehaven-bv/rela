---
id: PLAN-V74GWH0
type: planning-checklist
title: "Planning: Gate relation create and remove rules on every write path"
started: "2026-12-14"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Understanding

- [x] Problem/requirements clearly understood
- [x] Scope defined (what's in/out documented below)
- [x] Acceptance criteria documented with specific test scenarios

**Scope:**
In: a role's `relations:` rules (`create: false`, `remove: false`, a failing
`when:`) on every write that adds or removes an edge for a caller outside the
data-entry handlers: MCP on rela-server, scheduled Lua, background triggers,
flow and channel outputs, remote pulls, row references, CalDAV memberships and
`llm:` actions with `apply: auto`.

Out: attachment writes (the API checks the file property grant; MCP only
checks row update and is tracked in TKT-QCOPW30), `_actions` scripts, the CLI and stdio MCP (documented as
outside the gate), and the `fields:` gate in `rela test` actors.


**Acceptance Criteria:**
<!-- Each criterion must have a concrete test scenario -->
1. `create_relation` and `delete_relation` over MCP HTTP are refused when the
   role says `create: false` / `remove: false`; the store is unchanged and one
   `denied-write` record names the rule. A type the block allows still works.
2. The same holds for a scheduled Lua task.
3. The same holds for `ReplaceRelations`, `CreateLinked` (both directions),
   `CreateBatch` and a row-reference write on a field-gated handle. Nothing is
   written when one edge is refused.
4. CalDAV join, move and unlink are refused; editing a to-do that is already
   in the collection still works.
5. `llm:` with `apply: auto`: an incoming edge from the new entity is refused
   and the new entity is not written.
6. Trigger and cascade output, entity delete with cascade, scope clears,
   conversions, the CLI handle and `bypass_acl` write as before.
7. A source with a face the caller cannot read is judged as the web app judges
   it, and the answer does not depend on whether that face exists.

## Research

- [x] ~~For larger features: run `/research`~~ (N/A: extends an existing gate)
- [x] ~~Searched for existing libraries~~ (N/A: internal ACL policy)
- [x] Checked codebase for similar patterns or reusable code
- [x] ~~Looked for reference implementations in other projects~~ (N/A: rela-specific)
- [x] Reviewed relevant rela concepts for prior art

**Research Doc:** N/A

**Existing Solutions:**
- `entitymanager.FieldGated` and `FieldWriteGate` (TKT-0XL8MF) already mark the
  handles that write for a principal. `CheckRelationMetaWrite`
  (relation_meta_gate.go) is the same check for relation properties.
- `affordanceService.relationSources` / `validateRelationOp`
  (internal/httpapi/affordances.go) is the web rule to match.
- `affordances.CheckFieldWrite` is the precedent for one rule body that the
  gate and httpapi share.


## Approach

- [x] Technical approach chosen and documented
- [x] Approach builds on existing patterns (not reinventing)
- [x] Alternatives considered (document why rejected)
- [x] Dependencies identified (packages, APIs, types)

**Technical Approach:**

1. `affordances.CheckRelationOp(verdicts, relType, op)` holds the rule and
   returns a `FieldWriteError` with the web rule ids. `validateRelationOp` in
   httpapi calls it, so there is one rule body.
2. `FieldWriteGate` gets `CheckRelationOp`, and `CheckRelationMetaWrite` gets
   the same source argument. A hidden source uses
   `UnconditionalRelationVerdicts`.
3. `internal/entitymanager/relation_op_gate.go` holds one source function for
   both. A named tail, or a faceless type, is judged on its row. An edge of a
   whole faced entity is judged on the row being written, on each stored face
   the caller can read, and once unconditionally when a declared face is
   neither read nor readable on every row. This is the web rule.
4. Call sites, each after the ACL and the read gate of both ends:
   `CreateRelation`, `relationReplace.prepare` and `prepareRemoves`,
   `prepareLinkedRelation`, `prepareBatchRelation`, `deleteRelation`.
   An edge that exists answers "already exists" and a missing one "not found"
   before the rule is asked.
5. Row references: on a field-gated handle the check replaces the
   `RowRefEdgeGate` on ctx. Adds are judged on the new row, removes on the old
   one, before the entity write. `syncRowRefs` writes the edges with only the
   field gate dropped. References from templates and create hooks are operator
   output. References an automation sets on update are judged, as on the web.
6. CalDAV and `llm:` creates ask `CheckLinkedRelation` first, which judges the
   new row with its template defaults, so a refused edge writes nothing. A
   trigger on the new entity can still change the answer; the entity is then
   deleted as the caller, and stays when the caller may not delete it. They then create the entity and the edge in two writes,
   because only `CreateRelation` runs relation triggers and write-enforced
   relation rules. Other CalDAV membership writes and `llm:` relations use the
   gated handle. CalDAV property gating does not change here.
7. A CalDAV join that a relation rule refuses answers 403. A success would make
   a moving client remove the old membership. The property change made before
   it stays. A refused re-assertion by a stale edit answers as an ACL refusal
   does.

Residual: the data-entry API and row references of a new entity are judged
without template defaults, and linked creates do not judge values a hook or
trigger sets (TKT-95XCNUY).

What stays ungated, and why:
- Trigger outputs and cascades: operator configuration. They run with
  `cascadeWrite` or through `gated()`, which drops the field gate, as for
  properties (RR-00ERM9).
- Entity delete with cascade, and edges cleared by a relation `within:` scope:
  the web app asks the delete ACL for each edge and not the relation rules.
  Refusing here would make an entity undeletable over MCP only.
- Type conversions: edges move with the entity; the web app has no check
  either. Task-item conversions are checked, by their offer and by the write.
- Copies: the web copy has its own edge gate. `copy:` outputs of flows run as
  operator configuration.
- `bypass_acl`: skips every gate and leaves its own audit record.

Rejected: gating every handle by default. The CLI, provisioning, flow headers
and the web handlers share the default handle, so each would need an opt-out.
Rejected: a check per transport. That is how the gap arose.


**Files to modify:**
internal/affordances/fieldwrite.go; internal/entitymanager/{manager,cardinality,
linked,batch,rowrefs,relation_op_gate}.go; internal/httpapi/{affordances,app,
caldav_write,actions_llm_apply,write_handler}.go;
docs-project/entities/guides/GUIDE-acl-security.md and GUIDE-acl-overview.md.


## Security Considerations

- [x] Input sources identified (user input, config, external APIs)
- [x] Input validation approach defined (allowlist preferred over blocklist)
- [x] Security-sensitive operations identified (file access, auth, crypto)
- [x] Error handling doesn't leak sensitive information

**Input Sources & Validation:**
Relation type, source, tail and target come from MCP arguments, Lua, CalDAV
paths, flow and channel recipes and model output. Their validation is
unchanged; the new check runs after it. `acl.yaml` is operator configuration
and is validated at load.


**Security-Sensitive Operations:**
Threat model. Actor: an authenticated principal, or an agent acting for one,
whose role may write the source but whose `relations:` block refuses the edge.

| Threat | Handling |
|---|---|
| Use another transport to add or remove a refused edge | One check in the manager, on every field-gated handle |
| Reach the edge indirectly: row reference, linked create, replace, batch, conversion | Checked in each shared path; conversion and cascade delete are listed above as decided exceptions |
| Learn that a hidden entity exists from refusal text | The check runs after the read gate; a hidden end still answers not found |
| Learn a hidden face's content or existence from a `when:` | Hidden and absent faces get the same unconditional judgement |
| Probe without a trace | `denied-write` record through `recordFieldDenial` |
| Read failure decides the verdict | The error is returned and nothing is written |
| Gate dropped by wiring | Test through `RemoteMCPServer` and the scheduler's own deps, not only a fixture |
| Elevation by the new handle | `FieldGated` only adds checks; it keeps the same ACL and principal |

Residual: the verdict is computed before the store transaction, as the ACL and
the property gate are. A concurrent edit of a property used in `when:` can make
it stale. `_actions` scripts stay outside the gate by documented design.


## Test Plan

- [x] Test scenarios documented for each acceptance criterion
- [x] Edge cases identified and documented
- [x] Negative test cases defined (invalid input, error conditions)
- [x] Integration test approach defined (not just unit tests)

**Test Scenarios:**
1: dataentrywire test over the production MCP server. 2: appbuild test with the
scheduler's deps. 3 and 6: entitymanager table tests with a fake gate, plus
appbuild tests with a real policy. 4: CalDAV tests through the router.
5: httpapi llm apply test. 7: appbuild test comparing the manager and web
verdicts on a faced type.


**Edge Cases:**
Existing edge re-created; missing edge deleted; new entity with blank id;
content-scoped tail; identity edge on a faced type with a hidden face; `when:`
on the source's properties; two roles where one lifts the other's refusal;
relation type the block does not list; nil policy.


**Negative Tests:**
Each refusal asserts the rule id, the audit record and an unchanged store. A
store or gate error refuses the write.


### Planner of proposed changes

Added after proposal mode landed on develop. The planner had its own relation
gate, which judged every stored face of the source, unreadable ones included.

- The planner asks the same rules as a live write, on the same sources, so a
  proposal cannot tell a caller what an unreadable face holds.
- The source is judged with the rows and values that earlier changes in the
  proposal give it, computed values included. A row they create counts as
  hidden unless the caller reads every row of its type and face.
- What only the apply checks is listed in `internal/entitymanager/AGENTS.md`.

## Risk Assessment

- [x] Technical risks assessed with mitigations
- [x] Security risks assessed (see Security Considerations)
- [x] Effort estimated (xs/s/m/l/xl)

**Risks:**
- Scheduled tasks, flows, channel outputs and remote pulls that write such
  edges start to fail. Mitigation: upgrade note in the ACL guide. The refusal
  names the rule and the audit record names the role.
- Proposal mode PRs touch the same package. Mitigation: new code in its own
  file, small call sites, and a message to that session. Effort: m.


## Documentation Planning

For enhancements: identify what documentation needs updating.

- [x] User-facing docs identified (skip if internal refactor)
- [x] Docs-checklist will be created when entering implementation

**Documentation Impact:**
GUIDE-acl-security (scope list and upgrade note) and GUIDE-acl-overview (where create/remove rules apply).


## Design Review

- [x] Run `/design-review` before starting implementation
- [x] All critical/significant findings addressed in plan

**Design Review Findings:** RR-G48NQL2, RR-0AGKV9N, RR-5UBV310, RR-V6IG85N, RR-GD80X28, RR-N1EY6XZ, RR-B0IHTV7, RR-ZZG99NG, RR-MSCW1PK, RR-OQFH0Z2
