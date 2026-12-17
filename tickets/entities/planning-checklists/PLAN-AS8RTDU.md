---
id: PLAN-AS8RTDU
type: planning-checklist
title: 'Planning: Judge relation rules with template defaults in the web API and for row references'
started: "2026-12-16"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Understanding

- [x] Problem/requirements clearly understood
- [x] Scope defined (what's in/out documented below)
- [x] Acceptance criteria documented with specific test scenarios

**Scope:**

In: the `relations:` rules (`create: false` with a `when:` on the source row)
judge a NEW source row with its template defaults and computed values on
three paths: the web API single create with `relations` in the body
(`handleV1CreateEntity`), the web API batch (`batchHandler.gate`), and a row
reference in a `rows` property of a new entity (`checkRowRefs` from
`Manager.CreateEntity`).

Out: the field gate (`visible:`/write grants on properties) keeps judging the
caller's own values only (RR-00ERM9). Refs that a template default puts in a
`rows` property are not checked as caller writes (unchanged). Values set by a
before-save trigger are not judged before the write (decision below).

**Acceptance Criteria:**

1. A web API create whose relation a rule refuses only because of a template
   default answers 403 and stores no entity.
2. The same for a rule that depends on a computed property.
3. A batch with such an entity and relation answers 403 and stores nothing.
4. A create with a row reference that such a rule refuses answers 403 and
   stores no entity, on the manager (every transport).
5. A caller value that overrides the default still decides (an allowed create
   with the override succeeds).

## Research

- [x] ~~For larger features: run `/research`~~ (N/A: small change)
- [x] ~~Searched for existing libraries~~ (N/A: internal rule path)
- [x] Checked codebase for similar patterns or reusable code
- [x] ~~Looked for reference implementations in other projects~~ (N/A: internal)
- [x] Reviewed relevant rela concepts for prior art

**Research Doc:** N/A

**Existing Solutions:**

`rowToCreate` (linked and batch creates in the manager, TKT-ZNS7V8) builds
the row with `proposeCreate`, `canonicalizeStoredProps` and
`Computed.Evaluate`. `Manager.ValidateCreate` builds the same row through
`buildCandidateEntity` and is already on the web handler's `entityMutator`
interface for the form's dry run.

## Approach

- [x] Technical approach chosen and documented
- [x] Approach builds on existing patterns (not reinventing)
- [x] Alternatives considered (document why rejected)
- [x] Dependencies identified (packages, APIs, types)

**Technical Approach:** (revised after design review)

- Web API single create: when the body has relations, build the judged row
  with `h.manager.ValidateCreate`, clear its dry-run id, set the request face,
  and pass it to `gateCreateRelationAffordances`. That gate is the only rule
  check on this path: the web handle is not field gated, so the relation write
  after the create does not judge the rules. A `ValidateCreate` error is
  answered by the same mapping as a `CreateEntity` error (`writeCreateError`).
- Batch: `judgeRows` builds the same row per batch entity for
  `relationSources`. The field gate keeps the caller-only candidate.
- Row refs: `checkNewRowRefs` builds the row with `newRow` on every handle
  (field gated or not) and passes it to `checkRowRefRules` and to the
  transport's `RowRefEdgeGate`. The deltas still come from the caller's values.
- Hook-set values: not judged before the write on any create path, documented
  in GUIDE-acl-security.

Alternative rejected: judging the stored row after the create and deleting
the entity on refusal. That writes and then compensates, and leaves audit and
version rows of an entity that never should have existed.

**Files to modify:**

`internal/httpapi/write_handler.go`, `internal/httpapi/batch_handler.go`,
`internal/entitymanager/manager.go` (row refs), `rowrefs.go`, tests in
`internal/httpapi` and `internal/entitymanager`, GUIDE-acl-security.

## Security Considerations

- [x] Input sources identified (user input, config, external APIs)
- [x] Input validation approach defined (allowlist preferred over blocklist)
- [x] Security-sensitive operations identified (file access, auth, crypto)
- [x] Error handling doesn't leak sensitive information

**Input Sources:** the request body (properties, relations, face, variant);
operator config (templates, computed properties, `acl.yaml`).

**Security-Sensitive Operations:**

Threat model (revised). The change makes the gate before the write stricter
and only that: a template default or computed value can turn an allowed edge
into a refused one, and a caller value still replaces the default. On the web
API that gate is the only rule check, so before this change a rule that read a
default could be passed. The judged row is built from the request and config,
is not stored or returned, and its dry-run id is cleared so no stored row is
read as the new entity's. Computed values cannot read other rows
(`related(...)` is refused at load). Residual: a value that a before-save
trigger sets is not judged before the write.

## Test Plan

- [x] Test scenarios documented for each acceptance criterion
- [x] Edge cases identified and documented
- [x] Negative test cases defined (invalid input, error conditions)
- [x] Integration test approach defined (not just unit tests)

**Test Scenarios:**

Through the router: single create and batch with a template default that the
rule's `when:` refuses (criteria 1, 3) and with an override that allows it
(5). A computed property case (2). Manager test: create with a row ref refused
by a default (4).

**Edge Cases:**

- Body without relations: no `ValidateCreate` call (no extra cost).
- Template variant chosen in the request.
- Faced type: the row carries the request face.

**Negative Tests:** a `ValidateCreate` hard error (unknown variant) answers the
same status as before.

## Risk Assessment

- [x] Technical risks assessed with mitigations
- [x] Security risks assessed (see Security Considerations)
- [x] Effort estimated (xs/s/m/l/xl)

**Risks:** `ValidateCreate` per request costs one template and computed pass;
only when the body has relations, and once per batch entity (batch size is
capped). Effort: s.

## Documentation Planning

- [x] User-facing docs identified (skip if internal refactor)
- [x] Docs-checklist will be created when entering implementation

**Documentation Impact:**

- [x] GUIDE-acl-security: the rules judge a new row with its defaults on every path; trigger values are not judged before the write
- [x] ~~docs/metamodel.md~~ (N/A)
- [x] ~~docs/cli-reference.md~~ (N/A)
- [x] ~~docs/data-entry.md~~ (N/A)
- [x] ~~AGENTS.md~~ (N/A)
- [x] ~~README.md~~ (N/A)
- [x] ~~N/A~~ (docs change above)

## Design Review

- [x] Run `/design-review` before starting implementation
- [x] All critical/significant findings addressed in plan

**Design Review Findings:** RR-6W6KVTK, RR-1895URJ (significant, addressed); RR-3D8DWUY (minor, addressed).
