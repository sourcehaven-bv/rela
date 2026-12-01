---
id: PLAN-STU0P6S
type: planning-checklist
title: 'Planning: Rows: reference fields and virtual relations'
started: "2026-11-30"
completed: "2026-11-30"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Understanding

- [x] Problem/requirements clearly understood
- [x] Scope defined (what's in/out documented below)
- [x] Acceptance criteria documented with specific test scenarios

**Scope:**

In scope:

- A rows property may declare `refs:`, mapping a row field to a relation
type: `rows: {max: 50, fields: {item: {type: string}}, refs: {item:
uses-ingredient}}`. The cell holds the target entity id (a string).
- The references become derived relations: real edges of the named relation
type from the owner to each distinct target, kept in step by the entity manager
on every create and update. Tracer, `related(...)`, backlinks and roll-ups see
them with no change, because they are ordinary relations.
- The sync is diff-based: a write adds an edge for each id it adds and
deletes the edge of each id no cell holds any more. An unchanged cell never
touches an edge, so derived edges stay ordinary relations that copy, convert,
rename and hand edits treat as usual (design review RR-82XZV9N).
- Write checks: a newly added reference must name an entity of the
relation's single `to` type that the writer can read. Otherwise the write fails
with the same "no such entity" message for missing and hidden.
- Read: a rows property that holds a reference the reader cannot read is
redacted as a whole, through the existing `visible:` redaction path (field
verdicts), so every read-out path inherits it.

Out of scope (follow-ups): row keys (TKT-U0M2FS1), weighted roll-ups
(TKT-7N2PVBV), a row quantifier in filters, a ref picker in the rows form widget
(cells stay text inputs), more than one target type per ref, atomic entity +
relation commit (the sync is idempotent instead), cleaning dangling cells when a
target is deleted.

**Acceptance Criteria:**

1. Schema: `refs:` naming a declared field and a relation type whose `from`
includes the owner type and whose `to` is exactly one type loads; a bad field,
unknown relation, wrong `from`, several `to` types, a relation used by two refs,
or `refs` on a non-string field fails to load.
2. Creating a recipe with two rows referencing ING-1 and ING-2 creates edges
recipe --uses-ingredient--> ING-1 and ING-2; removing a row deletes its edge;
two rows naming the same target make one edge.
3. A hand-deleted edge is not recreated by a write that leaves its cell
unchanged.
4. A write that adds a reference to a missing or unreadable entity fails
with the same message.
5. A reader who cannot read ING-2 sees the rows property redacted; a reader
who can sees it.
6. A writer who cannot read a referenced target cannot change that rows
property (preserve-or-refuse), so a redacted read cannot clobber it.

## Research

- [x] For larger features: run `/research` to create a structured research doc
- [x] Searched for existing libraries that solve this problem
- [x] Checked codebase for similar patterns or reusable code
- [x] Looked for reference implementations in other projects
- [x] Reviewed relevant rela concepts for prior art

**Research Doc:** RES-M4RSM7A (open question 3, option a: derive relations on
write).

**Existing Solutions:**

- `entitymanager/managed.go`: write-path refusal of a relation type only one
writer may touch; the row-derived rule copies its shape.
- `affordances.PolicyResolver.fieldVerdicts` + `PrimeTraversals`: the one
funnel for `visible:` redaction, with page-level priming. The ref verdict joins
it, primed the same way.
- `linked.CheckRelate`: pre-authorization of a relation write without writing.
- External: Notion/Airtable "linked record" columns materialize the link as a
two-way relation; same choice.

## Approach

- [x] Technical approach chosen and documented
- [x] Approach builds on existing patterns (not reinventing)
- [x] Alternatives considered (document why rejected)
- [x] Dependencies identified (packages, APIs, types)

**Technical Approach:**

1. `metamodel/rows.go`: `RowsDef.Refs map[string]string` (field -> relation
type). Validated at load. `Metamodel.RowRefs(entityType)` and
`Metamodel.RowDerivedRelation(relType)` lookups. Helper `RowRefTargets(def,
value) []string` returns the distinct non-empty ids.
2. `entitymanager/rowrefs.go`:
   - before the write (create, update, patch): for each rows property with
refs whose value changed, (a) if the stored value holds a ref to an existing
entity the writer cannot read, refuse; (b) each added id must be readable by the
writer and of the target type, else a validation error; (c) `CheckRelate` for
the derived type when edges are added.
   - after the write: sync edges. Desired = distinct ids over all ref
fields mapping to the relation, before and after the write. Create an edge per
added id and delete one per removed id through `Manager.CreateRelation` /
`DeleteRelation`, so audit, ACL, relation rules and triggers run as for any
relation write.
3. `affordances`: in `fieldVerdicts`, a rows property with refs is set not
visible when any ref id is unreadable by the request (`ReadableFacesMany` on the
target type). `PrimeTraversals` primes the ref verdicts for the page in one call
per target type. `SearchFieldScope` gates every rows property with refs on every
row.

Alternatives rejected:

- Read-time virtual relations (teach tracer, relresolve, pg/sqlite graph SQL
and roll-ups to read rows): touches every backend's query builder.
- Per-cell blanking in `visibility.Redact`: Redact takes property names only,
and blanking a cell makes a form save clobber it.
- A `ref` property type on `PropertyDef`: the struct is at its plimsoll field
cap; `refs:` keeps the field a plain string for every consumer.

**Files to modify:** `internal/metamodel/rows.go` (+tests),
`internal/entitymanager/rowrefs.go` (new) and hooks in `manager.go`,
`internal/affordances/resolver.go`, `traversal.go`, `docs-project` metamodel
page for rows.

## Security Considerations

- [x] Input sources identified (user input, config, external APIs)
- [x] Input validation approach defined (allowlist preferred over blocklist)
- [x] Security-sensitive operations identified (file access, auth, crypto)
- [x] Error handling doesn't leak sensitive information

**Threat model:**

| Threat | Mitigation |
|---|---|
| T1 Existence oracle on write: add a ref to a guessed id and see "hidden" vs "missing" | One message and error type for both; the check runs through the writer's read gate. |
| T2 Content/existence leak on read: a reader sees the id of a hidden target in a cell | Whole rows property redacted when any ref is unreadable, through field verdicts (all read paths, history included). The `[redacted]` marker is the accepted one-bit channel. |
| T3 Clobber: a reader with a redacted property saves the form and erases hidden refs | A writer who cannot read a stored ref target cannot change that property; PatchEntity leaves unnamed properties alone. |
| T4 Edges and cells disagree after a hand edit | Accepted: edges are ordinary relations under the relation ACL; a cell is the author's statement, an edge the graph fact. |
| T5 Privilege bypass via sync: the sync creates edges the writer may not create | Sync writes run as the ctx principal through the normal relation ACL, probed before the entity write and audited on refusal. Data-entry also attaches its relation affordance gate (create and remove), so a rows cell cannot make an edge a relation PATCH would refuse. |
| T6 Edge leak through trace/related | Edges are ordinary relations; the tracer decorator and gated `related(...)` already hide edges to hidden endpoints. |
| T7 Search oracle on ids in cells | Rows values are not indexed (`search.IndexText` folds string properties only), and `SearchFieldScope` gates the property so hits never carry it. |
| T9 TOCTOU between check and sync | Accepted: an edge to a target that became hidden is gated at read on both endpoints. |
| T8 Cost: per-row target checks on list reads | Ref verdicts primed per page (one `ReadableFacesMany` per target type); unprimed paths fall back to one call per row, like traversals today. |

**Input Sources & Validation:** row cells from API/Lua/MCP/CLI: string ids,
checked for type, existence and readability on add; schema `refs:` from the
operator, validated at load.

**Security-Sensitive Operations:** relation writes (ACL, audit), read redaction
(field verdicts).

## Test Plan

- [x] Test scenarios documented for each acceptance criterion
- [x] Edge cases identified and documented
- [x] Negative test cases defined (invalid input, error conditions)
- [x] Integration test approach defined (not just unit tests)

**Test Scenarios:** AC1 table test in `metamodel/rows_test.go`. AC2-4, AC6 in
`entitymanager/rowrefs_test.go` on memstore with a declarative ACL. AC5 in
`affordances` (verdict) and `visibility` (Reader returns the property redacted).

**Edge Cases:** empty cell; same id twice; non-string cell (validation); row
removed; whole property cleared; dangling ref to a deleted target is kept on
save and does not block it; no ACL (Nop) redacts nothing.

**Negative Tests:** add ref to hidden id and to missing id give equal errors;
direct relation write refused; writer without relation create permission refused
before the entity changes.

## Risk Assessment

- [x] Technical risks assessed with mitigations
- [x] Security risks assessed (see Security Considerations)
- [x] Effort estimated (xs/s/m/l/xl)

**Risks:** entity and edge writes are not one transaction: a failure between
them leaves edges stale until the next save (sync is idempotent and reports the
error). A dangling ref hides the property from readers whose access to the
target type is row-gated, until someone edits the row. Effort: l.

## Documentation Planning

- [x] User-facing docs identified (skip if internal refactor)
- [x] Docs-checklist will be created when entering implementation

**Documentation Impact:** docs-project rows/metamodel page (`refs:`),
`docs/acl-security.md` note on row refs.

## Design Review

- [x] Run `/design-review` before starting implementation
- [x] All critical/significant findings addressed in plan

**Design Review Findings:** RR-82XZV9N, RR-7X0K77I, RR-UJCA9KY, RR-WLBLXPC
(significant, addressed by the diff-based sync and search gate), RR-0IHICAB
(minor, ordering).
