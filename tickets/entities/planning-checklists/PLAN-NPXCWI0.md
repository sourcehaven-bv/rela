---
id: PLAN-NPXCWI0
type: planning-checklist
title: 'Planning: Move SPA shell into internal/dataentry'
started: "2026-11-30"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Understanding

- [x] Problem/requirements clearly understood
- [x] Scope defined (what's in/out documented below)
- [x] Acceptance criteria documented with specific test scenarios

**Scope:**
In: new `internal/dataentry` with the embedded SPA, editor bundle, shell boot,
custom/ injection, SPA root handler, `CheckEmbeddedSPA`, `EmbeddedBuildID`;
`httpapi.WithUI`; wiring, build paths, arch-lint, archplan, coverage floor.
Out: nav/sidebar/dashboard/theme/settings handlers (phase 3) and the
`dataentryconfig` split (phase 4). `apps_css.go` stays: it serves an API path.

**Acceptance Criteria:**
1. httpapi does not import dataentry (`just arch-lint`).
2. A full build serves `/`, `/static/`, `/_custom/` and the editor bundle as before (dataentry tests, TestRouter_UIOption).
3. A headless build is API-only (TestHeadless_Router, TestHeadless_NoEmbeddedUI, TestHeadless_RouterOptionsAddsNoUI).

## Research

- [x] ~~For larger features: run `/research` to create a structured research doc~~ (N/A: mechanical move)
- [x] ~~Searched for existing libraries that solve this problem~~ (N/A: package move)
- [x] Checked codebase for similar patterns or reusable code
- [x] ~~Looked for reference implementations in other projects~~ (N/A: package move)
- [x] Reviewed relevant rela concepts for prior art

**Research Doc:** N/A

**Existing Solutions:**
Reuses the existing RouterOption seam and the Set*-before-NewRouter pattern
was rejected because App is at its plimsoll cap.

## Approach

- [x] Technical approach chosen and documented
- [x] Approach builds on existing patterns (not reinventing)
- [x] Alternatives considered (document why rejected)
- [x] Dependencies identified (packages, APIs, types)

**Technical Approach:**
`httpapi.WithUI(func(UIHost) UI)`; `UI` has Mount, Root and EditorBundle.
Without it NewRouter serves `HeadlessRoot`. `dataentry.RouterOptions` adds the
option in a full build and nothing in a headless one.

**Files to modify:**
internal/httpapi (router, apps_editor, apps_handler, collab, headless),
internal/dataentry (new), cmd/rela-server, cmd/rela-desktop,
internal/docscapture, internal/tenanthost, frontend vite configs, justfile,
CI workflows, .gitignore, .go-arch-lint.yml, .archplan, .testcoverage.yml.

## Security Considerations

- [x] Input sources identified (user input, config, external APIs)
- [x] Input validation approach defined (allowlist preferred over blocklist)
- [x] Security-sensitive operations identified (file access, auth, crypto)
- [x] Error handling doesn't leak sensitive information

**Input Sources & Validation:**
Unchanged: request paths under `/_custom/` go through validCustomEntry and the
loader's os.Root.

**Security-Sensitive Operations:**
UI paths stay on the outer mux inside the same host/origin/stamp wrappers and
outside the JWT gate and ACL, as before.

## Test Plan

- [x] Test scenarios documented for each acceptance criterion
- [x] Edge cases identified and documented
- [x] Negative test cases defined (invalid input, error conditions)
- [x] Integration test approach defined (not just unit tests)

**Test Scenarios:**
See acceptance criteria. Shell injection tests now run against a stub build,
so they no longer skip in CI.

**Edge Cases:**
No frontend build; disable_custom_injection; traversal under `/_custom/`.

**Negative Tests:**
`dataentry.New` rejects a missing Files or Config.

## Risk Assessment

- [x] Technical risks assessed with mitigations
- [x] Security risks assessed (see Security Considerations)
- [x] Effort estimated (xs/s/m/l/xl)

**Risks:**
A UI-serving caller that forgets the option becomes API-only; every caller is
updated and the frontend smoke test covers the desktop.

## Documentation Planning

- [x] ~~User-facing docs identified (skip if internal refactor)~~ (N/A: internal refactor)
- [x] ~~Docs-checklist will be created when entering implementation~~ (N/A: chore)

**Documentation Impact:**
internal/httpapi/AGENTS.md paths updated.

## Design Review

- [x] Run `/design-review` before starting implementation
- [x] All critical/significant findings addressed in plan

**Design Review Findings:** RR-XZAL78C, RR-FHRBYRR, RR-MXDKVDG, RR-48D0L5K
