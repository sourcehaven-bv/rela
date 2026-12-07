---
id: PLAN-03ZXZS0
type: planning-checklist
title: 'Planning: Sync merge: merge rows properties by row key'
started: "2026-12-05"
completed: "2026-12-05"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Understanding

- [x] Problem/requirements clearly understood
- [x] Scope defined (what's in/out documented below)
- [x] Acceptance criteria documented with specific test scenarios

**Scope:** In: `internal/syncmerge` (the pure three-way merge behind Lua
`rela.sync.merge`) merges a `type: rows` field by row key; `rela.sync.merge`
reports the row of a row conflict. Out: `internal/remotesync`. Its ledger stores
one digest per field, not the base value, so a per-row merge there needs per-row
base digests in the ledger, the push path, gone/delete checks and held
conflicts. It keeps refusing rows, now with an explicit error, and is a
follow-up ticket.

**Acceptance Criteria:**
1. A row added, edited or removed on one side only merges: Write carries rela's new rows, Push carries the other system's new rows.
2. Different rows edited on each side both merge: Write and Push both carry the union.
3. A row edited on both sides to different values is a conflict naming the field and row key.
4. A row edited on one side and removed on the other is a conflict.
5. A row added on both sides with the same key and different cells is a conflict.
6. In a conflict, Write keeps ours' version of that row and Push keeps theirs', so neither side loses an edit; the clean rows still merge.
7. Rows without a valid key, or with duplicate keys, on any side fall back to the whole-value three-way compare.
8. Reordering only is not a change.
9. A cell that does not fit its declared type, or an undeclared cell, from theirs is an ErrField.

## Research

- [x] ~~For larger features: run `/research`~~ (N/A: approach is a standard keyed three-way merge over an existing package)
- [x] Searched for existing libraries that solve this problem
- [x] Checked codebase for similar patterns or reusable code
- [x] ~~Looked for reference implementations in other projects~~ (N/A: keyed list merge is the textbook three-way merge applied per key)
- [x] Reviewed relevant rela concepts for prior art

**Research Doc:** N/A

**Existing Solutions:**
- `internal/syncmerge/merge.go` Merge: per-field three-way classification; reused per row.
- `internal/entitymanager/rowops.go`: row keys; `metamodel.ValidRowKey`, `metamodel.RowKeyField`.
- No library: the merge is ~100 lines over existing Equal/Canonical.

## Approach

- [x] Technical approach chosen and documented
- [x] Approach builds on existing patterns (not reinventing)
- [x] Alternatives considered (document why rejected)
- [x] Dependencies identified (packages, APIs, types)

**Technical Approach:**
- `fieldFor` maps rows to new `KindRows`; `Field.Cells` holds each declared cell typed by the same `fieldFor`.
- `Canonical` for rows: a list of objects; each cell canonicalized by its Field; `key` kept when `ValidRowKey`; an undeclared cell or a bad key is ErrField.
- `Equal`/`Digest` for rows: each row has a comparison form (sorted `name=key(cell)` including the key cell). Keyed rows (all keys valid and unique) compare as a set, otherwise as an ordered list.
- `Merge`: for a rows field with a base and keyed rows on all three sides, `mergeRows` decides per key: ours==theirs keep; base==ours take theirs; base==theirs keep ours; otherwise a `Conflict{Field, Row}`. It builds two lists: local (ours' order, theirs-only additions appended; ours' version of a conflicted row) and remote (theirs' order, ours-only additions appended; theirs' version). Write = local when it differs from ours; Push = remote when it differs from theirs. A cleared result is nil.
- Lua `resultTable` adds `row` to a conflict.
- remotesync `compileEntity`/relations: refuse `KindRows` with a clear message.

Alternatives: whole-field conflict when any row conflicts (rejected: blocks
clean rows, the task asks for them to merge); write theirs' conflicting row
(rejected: loses an edit).

**Files to modify:**
internal/syncmerge/{syncmerge.go,merge.go,rows.go,rows_test.go},
internal/lua/sync.go (+ test), internal/remotesync/config.go (+ test),
docs-project Lua sync guide.

## Security Considerations

- [x] Input sources identified (user input, config, external APIs)
- [x] Input validation approach defined (allowlist preferred over blocklist)
- [x] Security-sensitive operations identified (file access, auth, crypto)
- [x] Error handling doesn't leak sensitive information

**Input Sources & Validation:** Threat model. Theirs rows come from a connector
script, ultimately from an external system: untrusted. Each cell is
canonicalized against its declaration (allowlist of declared names; type
coercion); a key must pass `ValidRowKey` (allowlist charset, 64 chars) so it
cannot carry markup or paths. Invalid input is ErrField; nothing is written.
Ours and base come from gated reads; a redacted rows field is already an error
(no merge against a hidden value).

**Security-Sensitive Operations:** The merge is pure. Its Write goes through
`rela.update_entity`, so the entity manager still validates `max`, cell types
and ACL. Conflicts carry only values of fields the reader already reads. Size:
rows are bounded by `max` (≤1000) on ours/base; a connector's oversized theirs
list costs O(n) maps once, then the write is rejected by `max`.

## Test Plan

- [x] Test scenarios documented for each acceptance criterion
- [x] Edge cases identified and documented
- [x] Negative test cases defined (invalid input, error conditions)
- [x] Integration test approach defined (not just unit tests)

**Test Scenarios:** table test `TestMerge_Rows` with one case per criterion 1-8;
`TestCanonical_Rows` for 9; Equal/Digest agreement extended to rows; Lua test
runs `rela.sync.merge` over a rows field and reads `conflicts[1].row`;
remotesync config test refuses rows.

**Edge Cases:** empty/absent rows on any side; no base (BaseUnknown conflict);
keyless rows; duplicate keys; both sides remove the same row; both add the same
row identically; theirs Empty clears.

**Negative Tests:** undeclared cell, bad key, wrong cell type, non-list value.

## Risk Assessment

- [x] Technical risks assessed with mitigations
- [x] Security risks assessed (see Security Considerations)
- [x] Effort estimated (xs/s/m/l/xl)

**Risks:** Write and Push both set for one field is new for Merge callers;
documented on Result and in the guide. Effort: m.

## Documentation Planning

- [x] User-facing docs identified (skip if internal refactor)
- [x] Docs-checklist will be created when entering implementation

**Documentation Impact:** Lua sync guide in docs-project (rows merge by key).

## Design Review

- [x] Run `/design-review` before starting implementation
- [x] All critical/significant findings addressed in plan

**Design Review Findings:** RR-G11D4NH (significant, addressed: the connector
supplies theirs keys; mixed sides fall back), RR-EA8B2OL (minor, addressed:
Write and Push may both be set for rows).
