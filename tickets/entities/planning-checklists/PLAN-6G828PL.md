---
id: PLAN-6G828PL
type: planning-checklist
title: 'Planning: Harden per: entity row picking'
started: "2026-12-12"
completed: "2026-12-12"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Understanding

- [x] Problem/requirements clearly understood
- [x] Scope defined (what's in/out documented below)
- [x] Acceptance criteria documented with specific test scenarios

**Scope:** In: the three gaps from the BUG-8KDJRFP review (locked rows, empty
worlds picker, tests). Out: ACL grant related() on faced rows (TKT-IASYDD4).

**Acceptance Criteria:**
<!-- Each criterion must have a concrete test scenario -->
1. A git-crypt locked row is never judged by a validation rule, on the CLI and on the gated validators alike. Test: a per: entity rule over a family whose default-world face is locked judges the other face.
2. A row picker whose families scope does not cover a faced type is refused at construction. Test: validator.NewEntityRowPicker with a trivial families scope and a faced schema returns an error; appbuild and httpapi wiring use it.
3. Validator-level tests for a faced type the default world does not scope and for an alias type; an MCP gated per: entity test with a face-restricted reader.

## Research

- [x] ~~For larger features: run `/research` to create a structured research doc~~ (N/A: small hardening of BUG-8KDJRFP)
- [x] ~~Searched for existing libraries that solve this problem~~ (N/A: internal wiring)
- [x] Checked codebase for similar patterns or reusable code
- [x] ~~Looked for reference implementations in other projects~~ (N/A: internal wiring)
- [x] Reviewed relevant rela concepts for prior art

**Research Doc:** N/A

**Existing Solutions:**
<!-- Document what you found:
- Libraries considered (with pros/cons, why chosen or rejected)
- Similar patterns in codebase (file:line references)
- Reference implementations that inspired the approach
- Relevant concepts from rela-docs or rela-issues-and-design-tickets
-->

## Approach

- [x] Technical approach chosen and documented
- [x] Approach builds on existing patterns (not reinventing)
- [x] Alternatives considered (document why rejected)
- [x] Dependencies identified (packages, APIs, types)

**Technical Approach:**
- validation.CheckRule drops locked rows before filterCandidates.
- validator.NewEntityRowPicker(meta, world, families store.WorldScope) (EntityRowPicker, error) errors when families is unset or does not resolve a declared faced type. It returns the store.EntityRows closure with meta.ResolveAlias.
- appbuild.EntityRowPicker and MetaEntityRowPicker return (picker, error) through it; httpapi wireValidation calls it instead of its own closure.
- Rejected: checking inside store.EntityRows per call; it has no schema and would cost per run.

**Files to modify:** internal/validation/validation.go,
internal/validator/validator.go, internal/appbuild/worldsurface.go, appbuild.go,
appbuildtest/fixture.go, internal/httpapi/app.go, internal/cli/cli_wiring.go,
validate.go, tests, GUIDE-schema.md.

## Security Considerations

- [x] Input sources identified (user input, config, external APIs)
- [x] Input validation approach defined (allowlist preferred over blocklist)
- [x] Security-sensitive operations identified (file access, auth, crypto)
- [x] Error handling doesn't leak sensitive information

**Input Sources & Validation:** Schema (operator config), already validated at
load. Wiring without a families scope is a constructor error.

**Security-Sensitive Operations:** None new. Read-only validation; gated
validators keep listing through the reader gate.

## Test Plan

- [x] Test scenarios documented for each acceptance criterion
- [x] Edge cases identified and documented
- [x] Negative test cases defined (invalid input, error conditions)
- [x] Integration test approach defined (not just unit tests)

**Test Scenarios:** 1: validation unit test. 2: validator.NewEntityRowPicker
unit test. 3: validator per_entity_test cases and an MCP gated test.

**Edge Cases:** A family whose every row is locked: no finding. A schema with no
faced types: a trivial families scope is accepted. An entity at an undeclared
face keeps all rows (unchanged).

**Negative Tests:** NewEntityRowPicker with an unset scope or one missing a
faced type returns an error naming the type.

## Risk Assessment

- [x] Technical risks assessed with mitigations
- [x] Security risks assessed (see Security Considerations)
- [x] Effort estimated (xs/s/m/l/xl)

**Risks:** The CLI stops reporting findings on locked rows; those were judged
with empty properties, so they were false. Noted in the guide. Effort: s.

## Documentation Planning

For enhancements: identify what documentation needs updating.

- [x] User-facing docs identified (skip if internal refactor)
- [x] ~~Docs-checklist will be created when entering implementation~~ (N/A: one guide sentence; no separate docs task)

**Documentation Impact:** GUIDE-schema.md: one sentence that encrypted (locked)
rows are not checked.

## Design Review

- [x] Run `/design-review` before starting implementation
- [x] All critical/significant findings addressed in plan

**Design Review Findings:** none. Checked: httpapi familiesScope derives a scope
from the schema when no worlds are set, so the constructor check cannot break
it; the write path rejects locked entities before validation, so dropping them
in CheckRule changes no write outcome.
