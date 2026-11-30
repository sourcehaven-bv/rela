---
id: PLAN-CNXIASM
type: planning-checklist
title: 'Planning: Move SPA-only handlers into internal/dataentry'
started: "2026-11-30"
completed: "2026-11-30"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Understanding

- [x] Problem/requirements clearly understood
- [x] Scope defined (what's in/out documented below)
- [x] Acceptance criteria documented with specific test scenarios

**Scope:** In: stop serving the 12 SPA-only API routes from a headless httpapi
router; serve them through the UI seam in a full build with the same URLs and
behaviour. Out: splitting dataentryconfig (phase 4), moving the list-pipeline
handler code, frontend changes.

**Acceptance Criteria:**
1. A headless router answers the stdlib 404 for all 12 routes
(TestRouterWalk_HeadlessServesNoUIRoutes).
2. A full build serves all 12 on the gated /api/ mux with no-store
(TestUIRoutes_FullBuildServesThemOnTheAPIMux).
3. Full-build responses are unchanged (golden parity recordings unchanged).
4. Settings writes still need settings:edit in every ACL mode
(TestAppearanceWrites_Gate, TestAppearanceWrites_RefusedWithoutPermission).

## Research

- [x] ~~For larger features: run `/research` to create a structured research doc~~ (N/A: continues the phase 2 seam design)
- [x] ~~Searched for existing libraries that solve this problem~~ (N/A: internal package split)
- [x] Checked codebase for similar patterns or reusable code
- [x] ~~Looked for reference implementations in other projects~~ (N/A: internal package split)
- [x] Reviewed relevant rela concepts for prior art

**Research Doc:** N/A

**Existing Solutions:** The WithUI seam from TKT-IWE50Q0
(internal/httpapi/router.go) and the consumer-side interface rule in AGENTS.md.

## Approach

- [x] Technical approach chosen and documented
- [x] Approach builds on existing patterns (not reinventing)
- [x] Alternatives considered (document why rejected)
- [x] Dependencies identified (packages, APIs, types)

**Technical Approach:** The UI interface gains MountAPI(inner mux). The
settings, palette and theme handlers move to internal/dataentry and reach state
through func-field bundles AppearanceReads and AppearanceWrites on UIHost. The
seven list-pipeline handlers keep their code in httpapi and are passed as
UIHost.Routes. Moving them was rejected: they share filters with
/api/v1/{plural}, and world.go and asof.go judge two of them by path.

**Files to modify:**
internal/httpapi/{router.go,uihost.go,api_v1.go,app.go,world.go,asof.go,json_responses.go},
internal/dataentry/{ui.go,settings_handler.go,theme_*.go}, .go-arch-lint.yml,
docs-project GUIDE-postgres-backend.

## Security Considerations

- [x] Input sources identified (user input, config, external APIs)
- [x] Input validation approach defined (allowlist preferred over blocklist)
- [x] Security-sensitive operations identified (file access, auth, crypto)
- [x] Error handling doesn't leak sensitive information

**Input Sources & Validation:** JSON bodies (settings, palette; capped at 1
MiB), multipart logo (size cap, MIME sniff allowlist), theme zip (size and
expansion caps). Unchanged.

**Security-Sensitive Operations:** Saving the shared look needs settings:edit;
enforced in the handler and again in each AppearanceWrites capability. Routes
stay behind identity binding and the read gate by mounting on the inner /api/
mux.

## Test Plan

- [x] Test scenarios documented for each acceptance criterion
- [x] Edge cases identified and documented
- [x] Negative test cases defined (invalid input, error conditions)
- [x] Integration test approach defined (not just unit tests)

**Test Scenarios:** See acceptance criteria. Golden parity drives the full
router.

**Edge Cases:** Host refuses after the handler check passed (403); store failure
(500 without cause); oversized logo through the capability (413).

**Negative Tests:** Every write without permission is a 403 that saves nothing;
nil host fields are rejected by dataentry.New.

## Risk Assessment

- [x] Technical risks assessed with mitigations
- [x] Security risks assessed (see Security Considerations)
- [x] Effort estimated (xs/s/m/l/xl)

**Risks:** Mounting on the outer mux would bypass middleware: pinned by the
no-store test. Live replay losing the routes: the replay mux mounts the UI's API
routes.

## Documentation Planning

- [x] User-facing docs identified (skip if internal refactor)
- [x] ~~Docs-checklist will be created when entering implementation~~ (N/A: chore; the headless guide is updated directly)

**Documentation Impact:** GUIDE-postgres-backend headless section lists the
routes a headless server no longer serves.

## Design Review

- [x] Run `/design-review` before starting implementation
- [x] All critical/significant findings addressed in plan

**Design Review Findings:** RR-Z28D5AO, RR-OFN89O0 and the design findings
linked to TKT-9A12WUZ.
