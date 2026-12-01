---
id: PLAN-21VMVH9
type: planning-checklist
title: 'Planning: Split data-entry UI config from the API config'
started: "2026-11-30"
completed: "2026-11-30"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Understanding

- [x] Problem/requirements clearly understood
- [x] Scope defined (what's in/out documented below)
- [x] Acceptance criteria documented with specific test scenarios

**Scope:** In: `quick_entry` and `app.about` move to internal/dataentry/uiconfig
(types, parsing, validation); `/api/v1/_config` becomes a UI route served by
internal/dataentry. Out (verified API readers, see
.ignored/design-TKT-YW5N8WQ.md): navigation, spaces, builtins, header/list
buttons, entity panels (nav_status, export, `rela acl`, firstNavTarget read
them), pages, dashboards, next_action_bands/surfaces, styles, app.logo,
kanbans/calendars/gantts/sankeys. `app.disable_custom_injection` stays in
dataentryconfig because it is a security flag read before the UI.

**Acceptance Criteria:**
1. dataentryconfig has no QuickEntry/AboutConfig types; a file with both keys still loads and validates (uiconfig tests, httpapi load test).
2. Invalid quick_entry/about values are still rejected with the same messages (moved tests).
3. A binary without a registered UI validator rejects a file that sets these keys (dataentryconfig test).
4. `_config` JSON is unchanged in a full build (golden test) and 404 headless; unauthenticated `_config` is refused as before.

## Research

- [x] ~~For larger features: run `/research` to create a structured research doc~~ (N/A: follows the established phase 2/3 pattern)
- [x] ~~Searched for existing libraries that solve this problem~~ (N/A: internal refactor)
- [x] Checked codebase for similar patterns or reusable code
- [x] ~~Looked for reference implementations in other projects~~ (N/A: internal refactor)
- [x] Reviewed relevant rela concepts for prior art

**Research Doc:** N/A

**Existing Solutions:** UIHost closures (internal/httpapi/uihost.go), UI-owned
API routes from TKT-9A12WUZ.

## Approach

- [x] Technical approach chosen and documented
- [x] Approach builds on existing patterns (not reinventing)
- [x] Alternatives considered (document why rejected)
- [x] Dependencies identified (packages, APIs, types)

**Technical Approach:** dataentryconfig keeps the raw YAML of the UI-owned keys
in an opaque `UISection` captured by the normal decode, so every loader carries
it. uiconfig decodes and validates it. ValidateConfig runs a UI validator
registered by uiconfig and fails closed when a UI key is set but none is
registered. httpapi builds the API part of `_config` through `UIHost.Config`;
dataentry adds the UI keys. Rejected: a `Source []byte` field (loaders forget
it), a pointer-keyed cache, moving the navigation family now (API readers).

**Files to modify:**
internal/dataentryconfig/{config,validate,validate_quickentry,about}.go,
internal/dataentry/uiconfig/*, internal/dataentry/ui.go,
internal/httpapi/{schema_handler,uihost,router,api_v1}.go,
internal/apiwire/v1/responses.go, cmd/rela-desktop/quickentry.go,
.go-arch-lint.yml.

## Security Considerations

- [x] Input sources identified (user input, config, external APIs)
- [x] Input validation approach defined (allowlist preferred over blocklist)
- [x] Security-sensitive operations identified (file access, auth, crypto)
- [x] Error handling doesn't leak sensitive information

**Input Sources & Validation:** data-entry.yaml only. About links keep the
path-or-https allowlist at load, and uiconfig re-checks them when serving.

**Security-Sensitive Operations:** `_config` stays on the same inner mux and
middleware (auth, identity, world, as_of). disable_custom_injection is not
moved.

## Test Plan

- [x] Test scenarios documented for each acceptance criterion
- [x] Edge cases identified and documented
- [x] Negative test cases defined (invalid input, error conditions)
- [x] Integration test approach defined (not just unit tests)

**Test Scenarios:** See acceptance criteria 1 to 4.

**Edge Cases:** No UI keys set; about with only a version; unregistered
validator.

**Negative Tests:** Unregistered validator refuses UI keys; bad shortcut and
about links rejected; undecodable section answers 500 on `_config`.

## Risk Assessment

- [x] Technical risks assessed with mitigations
- [x] Security risks assessed (see Security Considerations)
- [x] Effort estimated (xs/s/m/l/xl)

**Risks:** A binary without uiconfig refuses UI keys: cmd/rela links it through
internal/cli, pinned by TestCLI_ChecksUIKeys. Effort: l.

## Documentation Planning

- [x] ~~User-facing docs identified (skip if internal refactor)~~ (N/A: internal refactor, no operator-visible change)
- [x] ~~Docs-checklist will be created when entering implementation~~ (N/A: chore)

**Documentation Impact:** internal/httpapi/AGENTS.md notes that `_config` is a
UI route.

## Design Review

- [x] Run `/design-review` before starting implementation
- [x] All critical/significant findings addressed in plan

**Design Review Findings:** RR-A159S4U, RR-GH5009F, RR-1WIM00A, RR-PN925D7,
RR-G64MSG5, RR-I8W97DH
