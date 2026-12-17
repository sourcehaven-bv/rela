---
id: PLAN-Y85CQ6K
type: planning-checklist
title: 'Planning: hide_empty_fields on an entry properties section'
started: "2026-12-16"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Understanding

- [x] Problem/requirements clearly understood
- [x] Scope defined (what's in/out documented below)
- [x] Acceptance criteria documented with specific test scenarios

**Scope:**
In: the `hide_empty_fields` config key, its validation, the wire value and
the docs. Out: the SPA filtering and toggle (rela-deck TKT-80JY31).

**Acceptance Criteria:**
1. The key decodes from YAML. (validate_hideemptyfields_test.go)
2. Config load accepts it on `display: properties` with `source: entry`, and
   refuses it on another display, another source, no source, and in a form
   side panel. (validate_hideemptyfields_test.go)
3. `hide_empty` on `source: entry` names `hide_empty_fields` in its error.
   (validate_hideempty_test.go)
4. The view response's section `hide` carries `empty_fields` for such a
   section, still with every field, and nothing for a section without the
   key. (views_hide_empty_fields_test.go)

## Research

- [x] ~~For larger features: run `/research` to create a structured research doc~~ (N/A: one config key on existing patterns)
- [x] Searched for existing libraries that solve this problem
- [x] Checked codebase for similar patterns or reusable code
- [x] Looked for reference implementations in other projects
- [x] Reviewed relevant rela concepts for prior art

**Research Doc:** N/A

**Existing Solutions:**
`hide_empty` (TKT-JT101B) for validation style; `hide_type`/`hide_id` and
`sectionHide` for carrying a presentation flag on `v1.ViewSection.Hide`.
No library applies.

## Approach

- [x] Technical approach chosen and documented
- [x] Approach builds on existing patterns (not reinventing)
- [x] Alternatives considered (document why rejected)
- [x] Dependencies identified (packages, APIs, types)

**Technical Approach:**
`ViewSection.HideEmptyFields`; `validateSectionHideEmptyFields` plus a
side-panel refusal; `sectionHide` adds `v1.SectionHideEmptyFields`.
Rejected: filtering fields on the server, since the SPA's toggle and inline
edit form need every field; a separate wire bool, since `hide` already
carries presentation flags.

**Files to modify:**
`internal/dataentryconfig/config.go`, `validate.go`, `internal/httpapi/
sections.go`, `views_handler.go`, `pkg/apiwire/v1/responses.go`,
`docs/data-entry.md`, `docs/data-entry/api-reference.md`, tests.

## Security Considerations

- [x] Input sources identified (user input, config, external APIs)
- [x] Input validation approach defined (allowlist preferred over blocklist)
- [x] Security-sensitive operations identified (file access, auth, crypto)
- [x] Error handling doesn't leak sensitive information

**Input Sources & Validation:**
`app.yaml` (operator). Allowlist: only `display: properties` with
`source: entry`. Errors name the view and section index.

**Security-Sensitive Operations:**
None. Gating and redaction are unchanged; the SPA treats a redacted field as
empty using `_redacted`, which is already served.

## Test Plan

- [x] Test scenarios documented for each acceptance criterion
- [x] Edge cases identified and documented
- [x] Negative test cases defined (invalid input, error conditions)
- [x] Integration test approach defined (not just unit tests)

**Test Scenarios:**
See Acceptance Criteria. The handler test runs the full `_views` path.

**Edge Cases:**
A section with the key and one without in the same view; no source.

**Negative Tests:**
Refusals in AC 2.

## Risk Assessment

- [x] Technical risks assessed with mitigations
- [x] Security risks assessed (see Security Considerations)
- [x] Effort estimated (xs/s/m/l/xl)

**Risks:**
A client that ignores `empty_fields` shows every field, which is today's
behaviour. Effort: s.

## Documentation Planning

- [x] User-facing docs identified (skip if internal refactor)
- [x] Docs-checklist will be created when entering implementation

**Documentation Impact:**
- [x] docs/data-entry.md - new section key and "Hiding empty fields"
- [x] docs/data-entry/api-reference.md - `hide` value

## Design Review

- [x] Run `/design-review` before starting implementation
- [x] All critical/significant findings addressed in plan

**Design Review Findings:** Reviewed together with rela-deck TKT-80JY31.
The findings for this side are RR on wire shape (use `hide`) and validation
scope (side panel, hint in the `hide_empty` error), both addressed above.
