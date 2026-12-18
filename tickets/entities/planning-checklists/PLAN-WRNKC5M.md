---
id: PLAN-WRNKC5M
type: planning-checklist
title: 'Planning: Configurable entity change log: combine, hide and show field values'
started: "2026-12-16"
completed: "2026-12-16"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Understanding

- [x] Problem/requirements clearly understood
- [x] Scope defined (what's in/out documented below)
- [x] Acceptance criteria documented with specific test scenarios

**Scope:** In: per-type `entity_views.<type>.change_log` (combine_within,
hide_properties, hide_system, show_values); server-side shaping in `GET
/api/v1/_changes`; old/new values kept at write time beside the audit record;
erasure with `history-purge --all`. Out: relation property values, body diffs,
values on fs/memory tiers, UI (separate rela-deck PR).

**Acceptance Criteria:**
1. A hidden field's values never appear in `/_changes` (TestChangeLog_HiddenFieldValuesNeverServed, TestEntityChanges_ValuesOfVisibleFieldsOnly).
2. Combining merges same user/tool/trigger updates within the window, oldest old to newest new (TestEntityChanges_Combines, TestEntityChanges_CombinedPageCursor).
3. hide_system and hide_properties leave records out (TestEntityChanges_HideSystemAndProperties, TestChangeLog_Config).
4. Values commit with the write and stay out of the hash chain (sqlaudittest ValuesStayOutOfTheChain, PruneDropsValues; entitymanager TestAudit_AC1_EntityUpdateRecordsChangedPropertyNames).
5. One batch values read per page (valueReads assertion).

## Research

- [x] ~~For larger features: run `/research` to create a structured research doc~~ (N/A: design doc and design review in .ignored covered the options)
- [x] Searched for existing libraries that solve this problem
- [x] Checked codebase for similar patterns or reusable code
- [x] ~~Looked for reference implementations in other projects~~ (N/A: builds on rela's own audit log and versioning)
- [x] Reviewed relevant rela concepts for prior art

**Research Doc:** N/A

**Existing Solutions:**
- `visibility.EntityChanges` (TKT-X1ZFO04) gates the list; extended, not replaced.
- Version snapshots (TKT-9INY0Y) considered as the value source and rejected: the sweep debounces writes and its times cannot be matched to audit records (design review).
- `FieldVisibleOnEveryRow` (BUG-WJSYQT) reused for names; a historical variant gates values.

## Approach

- [x] Technical approach chosen and documented
- [x] Approach builds on existing patterns (not reinventing)
- [x] Alternatives considered (document why rejected)
- [x] Dependencies identified (packages, APIs, types)

**Technical Approach:** `audit.Record.Values` (json:"-") filled on update_entity
by the entitymanager; sqlaudit writes `audit_values(seq, doc)` in the same
append (pg migration 0060, sqlite v47); `EntityChanges` reads values in one
batch per page and serves them only where `FieldValueVisibleOnEveryRow` holds;
`ChangesPresentation` carries the config, applied after ACL gating.

**Files to modify:** internal/audit, internal/audit/sqlaudit,
internal/entitymanager/audithook.go, internal/visibility/auditchanges*.go,
internal/affordances/fieldfilter.go, internal/httpapi/audit_handler.go,
internal/dataentryconfig/changelog.go, internal/cli/history_purge.go,
migrations, docs-project guides.

## Security Considerations

- [x] Input sources identified (user input, config, external APIs)
- [x] Input validation approach defined (allowlist preferred over blocklist)
- [x] Security-sensitive operations identified (file access, auth, crypto)
- [x] Error handling doesn't leak sensitive information

**Input Sources & Validation:** `app.yaml` change_log (operator config,
validated at load: duration range, no managed or empty names). Query params
unchanged (before/limit already validated).

**Security-Sensitive Operations:** Serving past property values: gated by
FieldValueVisibleOnEveryRow (historical rules, global roles only, unconditional
grants), pinned by a differential test against historical FieldVerdicts. Values
never enter the audit doc, JSONL or `/_audit`. Erasure: `history-purge --all`
deletes values; prune deletes them with rows. Threat model in
.ignored/design-TKT-60J7BMC.md.

## Test Plan

- [x] Test scenarios documented for each acceptance criterion
- [x] Edge cases identified and documented
- [x] Negative test cases defined (invalid input, error conditions)
- [x] Integration test approach defined (not just unit tests)

**Test Scenarios:** see Acceptance Criteria.

**Edge Cases:** Elided (>2 KiB) and pre-feature records show names only;
combined group at page boundary; system actors (system:, integration:,
webhook:); field hidden only by a conditional grant; field shown only by a
relation-conferred role.

**Negative Tests:** Invalid combine_within, managed hide_properties name; a
hidden field's name and values absent from the JSON.

## Risk Assessment

- [x] Technical risks assessed with mitigations
- [x] Security risks assessed (see Security Considerations)
- [x] Effort estimated (xs/s/m/l/xl)

**Risks:** Values duplicate stored data in the audit database: mitigated by
prune and purge paths and the 2 KiB cap. Effort: l.

## Documentation Planning

- [x] User-facing docs identified (skip if internal refactor)
- [x] Docs-checklist will be created when entering implementation

**Documentation Impact:**
- [x] docs/data-entry.md - UI changes (change_log block)
- [x] audit-log guide (values, erasure)

## Design Review

- [x] Run `/design-review` before starting implementation
- [x] All critical/significant findings addressed in plan

**Design Review Findings:** RR-7EQ3G8U, RR-A157NI4, RR-E7AYH2D, RR-FU0CJKF,
RR-JE0OBN9, RR-JZRTTFL, RR-LARGF61, RR-N0431Y8, RR-QGMQNOT, RR-SZ5QAWU,
RR-URU1ASA (all addressed)
