---
id: PLAN-4G71ZZJ
type: planning-checklist
title: 'Planning: Embedded rows v1: rows property kind, validation, search and roll-up'
started: "2026-11-28"
completed: "2026-11-29"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Understanding

- [x] Problem/requirements clearly understood
- [x] Scope defined (what's in/out documented below)
- [x] Acceptance criteria documented with specific test scenarios

**Scope:** In: `type: rows` with a `rows: {max, fields}` block on entity
properties; load-time checks; write-time validation of each row; refusal of rows
properties wherever a scalar is assumed (unique, computed, filters, sort,
group_by, list columns, conditions, relation properties); `rollup: {rows:
<prop>, count|sum}`; `rows` in the v1 PropertyDef wire type; docs. Out
(follow-ups): search folding (needs IndexText, MatchText, bleve and a
search_text backfill together), form widget, reference fields and virtual
relations, row keys and row patch operations, row filters, weighted roll-ups.

**Acceptance Criteria:**
<!-- Each criterion must have a concrete test scenario -->
1. A schema with a valid rows property loads; `max` missing, `max` > 1000, no fields, a reserved or invalid field name, or a non-scalar field type fails to load with a message naming the path. Test: metamodel loader table test.
2. A write with valid rows passes; a non-list, a non-map row, an unknown field, a missing required field, a bad cell type, or more than `max` rows is reported. Test: validation table test; entitymanager create test.
3. A rows property used in a filter, sort, group_by, list column, unique or relation property fails config/schema load. Test: loader and dataentryconfig tests.
4. `rollup: {rows: lines, count: true}` and `{rows: lines, sum: qty}` compute from the entity; a reader for whom the source property is hidden gets no value. Test: visibility rollup test.
5. A rows value round-trips through fsstore markdown and memstore unchanged. Test: storetest-style round trip.

## Research

- [x] For larger features: run `/research` to create a structured research doc
- [x] Searched for existing libraries that solve this problem
- [x] Checked codebase for similar patterns or reusable code
- [x] Looked for reference implementations in other projects
- [x] Reviewed relevant rela concepts for prior art

**Research Doc:** RES-M4RSM7A

**Existing Solutions:** No library needed. Patterns reused: record field rules
(`metamodel/records.go` validateRecordField, RecordFieldTypeAllowed);
`body_tasks` entity-local roll-up (`metamodel/rollup.go:279`,
`rollup/rollup.go:473`, `visibility/rollup.go:116`); file list validation
(`validation.go:555`). Store text checks already walk nested values
(`storeutil/props.go:74`).

## Approach

- [x] Technical approach chosen and documented
- [x] Approach builds on existing patterns (not reinventing)
- [x] Alternatives considered (document why rejected)
- [x] Dependencies identified (packages, APIs, types)

**Technical Approach:** Add `PropertyTypeRows = "rows"` and `PropertyDef.Rows
*RowsDef{Max int; Fields map[string]PropertyDef}` (plimsoll cap 22→23: one
schema key, the same reason as `scale`). Loader: validateRowsOptions; refuse
rows on relations, with unique/list/computed/default/required-with-default, and
in StringShaped. Validation: `case PropertyTypeRows` walks rows, reuses
validatePropertyValue per cell, soft InvalidType/InvalidValue errors as for
other types. Rollup: `RollupDef.Rows string` + count/sum, compiled like
body_tasks, computed from the stored row and gated per row on the reader's field scope. dataentryconfig: reject
rows properties in filters/sort/group_by/columns. Wire: `Rows` on
v1.PropertyDef.

**Files to modify:**
internal/metamodel/{types.go,loader.go,validation.go,rollup.go,metamodel.go,rows.go(new)},
internal/rollup/rollup.go, internal/visibility/rollup.go,
internal/dataentry/rollups.go, internal/dataentryconfig/validate*.go,
internal/predicatefns/env.go, internal/apiwire/v1/responses.go,
internal/dataentry/api_v1.go, docs-project metamodel entity.

## Security Considerations

- [x] Input sources identified (user input, config, external APIs)
- [x] Input validation approach defined (allowlist preferred over blocklist)
- [x] Security-sensitive operations identified (file access, auth, crypto)
- [x] Error handling doesn't leak sensitive information

**Input Sources & Validation:** schema.yaml (operator, trusted): load fails on
invalid rows block. Row values from API/MCP/Lua/CLI/markdown: allowlist per
declared field; unknown field, wrong type, too many rows are validation errors;
text checked for NUL/UTF-8 by storeutil.

**Security-Sensitive Operations:** Reads of rows values follow the owner ACL and
`visible:` on the whole property. The rows roll-up reads the stored row and shows a
value only where the reader may see both the roll-up and its rows property
(columnShown), so a hidden property yields no value. Threat model: rows values
follow the owner ACL and `visible:`; rows are read-only in the SPA and cannot
be filtered, sorted or grouped on, so no per-row oracle exists; the schema
bounds max to 1000 rows and 50 fields, and structure errors refuse the write;
search over row text is deferred to TKT-7JP7SGJ.

## Test Plan

- [x] Test scenarios documented for each acceptance criterion
- [x] Edge cases identified and documented
- [x] Negative test cases defined (invalid input, error conditions)
- [x] Integration test approach defined (not just unit tests)

**Test Scenarios:** See acceptance criteria 1–5; each names its test.

**Edge Cases:** Empty list = empty value (required fails). `max: 0` or negative
fails load. Exactly `max` rows passes; `max+1` fails. Cell holding a nested list
or map fails. yaml.v3 time.Time cells for date fields pass. Decimal cells as
strings and numbers.

**Negative Tests:** Invalid schema blocks: load error with path. Invalid values:
validation error naming property and row index. Rows properties in filters/sort:
config load error.

## Risk Assessment

- [x] Technical risks assessed with mitigations
- [x] Security risks assessed (see Security Considerations)
- [x] Effort estimated (xs/s/m/l/xl)

**Risks:** Risk: some consumer silently treats a list of maps as text (filter,
sort, predicates). Mitigation: StringShaped false, predicate env refuses, config
load refuses. Risk: shape hash change for existing schemas. Mitigation: add rows
to the shape only when set.

## Documentation Planning

For enhancements: identify what documentation needs updating.

- [x] User-facing docs identified (skip if internal refactor)
- [x] Docs-checklist will be created when entering implementation

**Documentation Impact:**
<!-- Which docs need updating? Check all that apply:
- [x] docs/metamodel.md - New metamodel features
- [x] docs/cli-reference.md - New/changed commands
- [x] docs/data-entry.md - UI changes
- [x] AGENTS.md - New patterns or conventions
- [x] README.md - Project-level changes
- [x] N/A - Internal change, no user-facing docs needed
-->

## Design Review

- [x] Run `/design-review` before starting implementation
- [x] All critical/significant findings addressed in plan

**Design Review Findings:** 17 review responses, all addressed: RR-04H5GX1,
RR-38PUWGH, RR-3YB423L, RR-5JWPVH3, RR-6TRDRD6, RR-7F155JL, RR-7OCM49F,
RR-9W577FV, RR-H7YHFG8, RR-QC3YQH4, RR-QGSDGTY, RR-RPV2PFT, RR-SF20CRI,
RR-T593ZD0, RR-TGZALAF, RR-V8MDCU5, RR-Y9QN38G. Critical: RR-38PUWGH (two-gate
roll-up), RR-SF20CRI (hard structural validation).
