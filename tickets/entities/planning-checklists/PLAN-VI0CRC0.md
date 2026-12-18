---
id: PLAN-VI0CRC0
type: planning-checklist
title: 'Planning: spaces[].after_create: stay on the page after a create'
started: "2026-12-16"
completed: "2026-12-16"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Understanding

- [x] Problem/requirements clearly understood
- [x] Scope defined (what's in/out documented below)
- [x] Acceptance criteria documented with specific test scenarios

**Scope:** In: the `spaces[].after_create` key, its validation, the `/_sidebar`
field, the Configure allowlist and the docs. Out: the SPA behaviour (rela-deck
TKT-OXH83V).

**Acceptance Criteria:**
1. `open`, `stay` and an unset key load; any other value fails with `spaces[<id>].after_create: unknown value ...` (TestValidateSpaces).
2. `/_sidebar` carries `"after_create": "stay"` for a current space with `stay`, and no `after_create` for `open`, unset, or without `spaces:` (TestSpaces_AfterCreate, TestSpaces_NoSpacesLeavesSidebarUnchanged).
3. The key is classified in the Configure allowlist (TestAllowlist_ClassifiesEveryKey).

## Research

- [x] ~~For larger features: run `/research` to create a structured research doc~~ (N/A: one config key)
- [x] ~~Searched for existing libraries that solve this problem~~ (N/A: config key)
- [x] Checked codebase for similar patterns or reusable code
- [x] ~~Looked for reference implementations in other projects~~ (N/A)
- [x] Reviewed relevant rela concepts for prior art

**Research Doc:** N/A

**Existing Solutions:** `SectionCreate.Flow` (`modal|page`) is the section
equivalent; `Space.QuickCreate` shows how a space key reaches `/_sidebar`.

## Approach

- [x] Technical approach chosen and documented
- [x] Approach builds on existing patterns (not reinventing)
- [x] Alternatives considered (document why rejected)
- [x] Dependencies identified (packages, APIs, types)

**Technical Approach:** `Space.AfterCreate` with constants
`SpaceAfterCreateOpen`/`Stay`; `validateSpaceAfterCreate` in `validateSpaces`;
`SidebarResponse.AfterCreate` (`omitempty`), set in the sidebar handler next to
`Create` only for `stay`.

Rejected: reusing `flow: modal|page` (the Create menu already uses a dialog; the
choice is where to go after it, not where the form shows); a per-form key (a
form serves every entry point that creates its type); a `ui.deck:` key keyed by
space id (duplicates the space list).

**Files to modify:** `internal/dataentryconfig/space.go` (+test),
`pkg/apiwire/v1/responses.go`, `internal/httpapi/views_handler.go`
(+`spaces_test.go`), `internal/configedit/allowlist.go`, `docs/data-entry.md`.

## Security Considerations

- [x] Input sources identified (user input, config, external APIs)
- [x] Input validation approach defined (allowlist preferred over blocklist)
- [x] Security-sensitive operations identified (file access, auth, crypto)
- [x] Error handling doesn't leak sensitive information

**Input Sources & Validation:** app.yaml, written by the owner or through
Configure. Allowlist of `open`/`stay`; the error names only the space id and the
value.

**Security-Sensitive Operations:** none. The value only steers the UI; the
create and link requests are authorized as before.

## Test Plan

- [x] Test scenarios documented for each acceptance criterion
- [x] Edge cases identified and documented
- [x] Negative test cases defined (invalid input, error conditions)
- [x] Integration test approach defined (not just unit tests)

**Test Scenarios:** see the acceptance criteria. The handler test goes through
`handleV1Sidebar`.

**Edge Cases:** unset key; `open` (not sent); no `spaces:` (not sent).

**Negative Tests:** `after_create: modal` fails the load.

## Risk Assessment

- [x] Technical risks assessed with mitigations
- [x] Security risks assessed (see Security Considerations)
- [x] Effort estimated (xs/s/m/l/xl)

**Risks:** none beyond a new optional key. Effort: xs.

## Documentation Planning

- [x] User-facing docs identified (skip if internal refactor)
- [x] Docs-checklist will be created when entering implementation

**Documentation Impact:** `docs/data-entry.md`: the spaces table, an
`after_create:` paragraph, the `/_sidebar` field list, the entity-page paragraph
and the sidebar group `create:` row.

## Design Review

- [x] Run `/design-review` before starting implementation
- [x] All critical/significant findings addressed in plan

**Design Review Findings:** reviewed together with rela-deck TKT-OXH83V (its
RR-1MS1QI, RR-GXAVWO, RR-A0P5YO, RR-P8LZCZ, RR-7EIMQO, RR-V0UB8E). The findings
that touch rela: serve the field only for `stay` (applied), document the
`/_sidebar` field and the group "+" (applied), contrast the value with a
section's `flow:` in the docs (applied).
