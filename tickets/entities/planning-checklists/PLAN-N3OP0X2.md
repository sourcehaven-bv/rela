---
id: PLAN-N3OP0X2
type: planning-checklist
title: 'Planning: Rows: single-row ops on the Lua, MCP and CLI write surfaces'
started: "2026-12-05"
completed: "2026-12-05"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Understanding

- [x] Problem/requirements clearly understood
- [x] Scope defined (what's in/out documented below)
- [x] Acceptance criteria documented with specific test scenarios

**Scope:**

In: row ops on Lua `rela.update_entity` (option `rows`), the MCP `update_entity`
tool (argument `rows`) and `rela update --rows`; one shared decoder from a
generic value to `map[string][]entity.RowOp`; tests per surface; guide docs.

Out: the HTTP PATCH (done in TKT-U0M2FS1), the form, sync, the elevated
`admin.update_entity` (its scope covers properties only).

**Acceptance Criteria:**
1. Each surface can insert, update and remove one row by key; other rows and
other properties are unchanged.
2. An op that cannot apply (unknown key, non-rows property) gives an error
that names the row operation, and nothing is written.
3. A malformed ops value (unknown op field, wrong type, empty list) is refused
before the write.
4. Rows ops combine with ordinary property changes in one write; naming the
same property in both is refused.

## Research

- [x] For larger features: run `/research` to create a structured research doc
- [x] Searched for existing libraries that solve this problem
- [x] Checked codebase for similar patterns or reusable code
- [x] Looked for reference implementations in other projects
- [x] Reviewed relevant rela concepts for prior art

**Research Doc:** N/A: RES-M4RSM7A covers row keys and ops; this ticket only
adds surfaces.

**Existing Solutions:**
- `entity.Patch.Rows`, `entitymanager.ErrRowOp` (TKT-U0M2FS1).
- The HTTP PATCH `rows` body field and its `ErrRowOp` mapping.
- `parseWriteOpts` in `internal/lua/writeopts.go` for strict Lua options.

## Approach

- [x] Technical approach chosen and documented
- [x] Approach builds on existing patterns (not reinventing)
- [x] Alternatives considered (document why rejected)
- [x] Dependencies identified (packages, APIs, types)

**Technical Approach:**
- `entity.DecodeRowOpsJSON(data)`: one strict JSON decode (unknown fields,
empty op lists and missing `op` refused) next to `RowOp`'s JSON tags. MCP and
Lua marshal their value first; Lua turns `values` into an object itself.
- Lua: `rela.update_entity(id, props, content, {rows = {...}})`, reusing
`expect`/`token`. `ErrRowOp` raises `rela.update_entity: rows: ...`.
- MCP: `update_entity` gains an object argument `rows`; `ErrRowOp` returns an
error result that says to re-read the entity.
- CLI: `rela update ID --rows '<json>'` (or `--rows @file`/`-`); `ErrRowOp`
returns a clear error.

**Alternatives rejected:**
- A separate `rela.update_rows` binding: duplicates target resolution, token
handling and warnings.
- Separate CLI flags per op (`--row-insert`): values are maps, so JSON is
needed anyway.

## Security Considerations

- [x] Input sources identified (user input, config, external APIs)
- [x] Input validation approach defined (allowlist preferred over blocklist)
- [x] Security-sensitive operations identified (file access, auth, crypto)
- [x] Error handling doesn't leak sensitive information

**Threat model:**
- Inputs: script tables, MCP arguments, CLI flag. All are decoded by one
allowlisting decoder; the manager validates keys and values.
- Authorization: unchanged. `PatchEntity` runs the field gate on the stored
value before the ops resolve, so a caller cannot edit a rows property it may not
write, and the result goes through the normal write validation and audit.
- No read-modify-write on any surface, so hidden properties are not erased.
- Cost: the manager caps ops per patch (`maxRowOps`).
- Errors: `ErrRowOp` messages name the property and the caller's own key;
the field gate runs first, so they never describe a property the caller cannot
write.

## Test Plan

- [x] Test scenarios documented for each acceptance criterion
- [x] Edge cases identified and documented
- [x] Negative test cases defined (invalid input, error conditions)
- [x] Integration test approach defined (not just unit tests)

**Test Scenarios:**
1. Decoder: table test of valid and invalid shapes.
2. Lua, MCP, CLI: insert, update and remove against a real manager; unknown
key errors; combined with a property change.

**Edge Cases:** empty Lua table for `values`; `values` cell set to nil (Lua
cannot express it; documented); same property in `rows` and properties.

**Negative Tests:** listed above.

## Risk Assessment

- [x] Technical risks assessed with mitigations
- [x] Security risks assessed (see Security Considerations)
- [x] Effort estimated (xs/s/m/l/xl)

**Risks:** low; additive options on existing write paths. Effort: m.

## Documentation Planning

- [x] User-facing docs identified (skip if internal refactor)
- [x] Docs-checklist will be created when entering implementation

**Documentation Impact:** the rows section of GUIDE-schema, plus the Lua and CLI
references where `update_entity` and `rela update` are described.

## Design Review

- [x] Run `/design-review` before starting implementation
- [x] All critical/significant findings addressed in plan

**Design Review Findings:** go-architect, 2026-12-05.
1. (significant) Field gate before resolve only on gated handles. Addressed:
MCP on rela-server and scheduled Lua get `FieldGated` handles, which check the
stored value first; the CLI and operator Lua act for the operator, who may read
everything. A gated MCP test pins the order.
2. (significant) HTTP decodes `rows` leniently. Deferred: the HTTP handler is
out of scope for this ticket; recorded as a follow-up.
3. (significant) Decoder taking `any` in `entity`. Addressed: one strict
JSON decoder instead.
4. (significant) MCP "no updates specified" guard. Addressed: guard on an
empty patch.
5. (minor) Lua cannot express a nil cell. Addressed: `rela.sync.EMPTY` in
`values` removes the cell.
6. (minor) CLI `--rows` with `-P` on the same property and stdin clash.
Addressed: both refused as flag errors.
7. (minor) Hints only for a missing key. Addressed: no extra hint text.
