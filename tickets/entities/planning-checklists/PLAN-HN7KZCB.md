---
id: PLAN-HN7KZCB
type: planning-checklist
title: 'Planning: Add pkg/uihost and switch dataentry to it'
started: "2026-12-01"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Understanding

- [x] Problem/requirements clearly understood
- [x] Scope defined (what's in/out documented below)
- [x] Acceptance criteria documented with specific test scenarios

**Scope:**
In: pkg/uihost (UI contract, Host, Snapshot, SchemaSummary, appearance bundles, JSON writers, logo and content-type helpers, errors), pkg/uihost/uiconf (aliases of the data-entry.yaml types the UI reads), httpapi building the Host, dataentry and uiconfig importing only pkg/** in non-test code, dataentry.Builder replacing RouterOptions. Out: relaapp/relaserver facade and the Headless global (PR 3), the arch-lint pin (PR 4).

**Acceptance Criteria:**
1. `go list` of internal/dataentry and uiconfig shows no rela import outside pkg/** and the dataentry tree.
2. A UI API route runs behind identity binding and the ACL (TestRouter_UIAPIRouteRunsBehindACL).
3. Host.Files reads only under custom/ (TestCustomFiles_RootedAtCustom).
4. The settings page shows the same properties and relations (TestSchemaSummary, settings handler tests).

## Research

- [x] For larger features: run `/research` to create a structured research doc (RES-68C6YOQ)
- [x] ~~Searched for existing libraries that solve this problem~~ (N/A: internal seam)
- [x] Checked codebase for similar patterns or reusable code
- [x] ~~Looked for reference implementations in other projects~~ (N/A: internal seam)
- [x] Reviewed relevant rela concepts for prior art

**Research Doc:** RES-68C6YOQ

**Existing Solutions:**
The UIHost seam in internal/httpapi/router.go and uihost.go already existed; this PR moves its types to pkg/uihost and removes the remaining internal types from it.

## Approach

- [x] Technical approach chosen and documented
- [x] Approach builds on existing patterns (not reinventing)
- [x] Alternatives considered (document why rejected)
- [x] Dependencies identified (packages, APIs, types)

**Technical Approach:**
Define the contract in pkg/uihost; httpapi aliases it and builds the Host. Replace `State func() *Schema` with a Snapshot DTO (config, lazy SchemaSummary, API config). Replace the internal 500 writer with Host.InternalError. Root Host.Files at custom/. Aliasing httpapi types from pkg was rejected: it would leak httpapi into the public API.

**Files to modify:**
pkg/uihost/*, pkg/uihost/uiconf/*, internal/httpapi (router.go, uihost.go, json_responses.go, apps.go, theme_logo.go, palette_service.go), internal/dataentry/*, cmd/rela-server, cmd/rela-desktop, internal/docscapture, archguard testdata.

## Security Considerations

- [x] Input sources identified (user input, config, external APIs)
- [x] Input validation approach defined (allowlist preferred over blocklist)
- [x] Security-sensitive operations identified (file access, auth, crypto)
- [x] Error handling doesn't leak sensitive information

**Input Sources & Validation:**
Custom asset paths from the URL: dataentry validates them, and the Host adapter refuses any name that fails fs.ValidPath before the read.

**Security-Sensitive Operations:**
UI API routes stay mounted inside the router chain (identity binding, ACL). Appearance saves stay guarded by settings:edit in httpapi. Internal errors go through Host.InternalError, which logs the cause and sends a generic body.

## Test Plan

- [x] Test scenarios documented for each acceptance criterion
- [x] Edge cases identified and documented
- [x] Negative test cases defined (invalid input, error conditions)
- [x] Integration test approach defined (not just unit tests)

**Test Scenarios:**
See acceptance criteria; plus the existing dataentry and httpapi suites, headless and sqlite tags, and the pkg API snapshot.

**Edge Cases:**
Nil builder (headless) serves no UI; empty or dot paths refused; merged property values across types.

**Negative Tests:**
New rejects a Host without InternalError; traversal names refused.

## Risk Assessment

- [x] Technical risks assessed with mitigations
- [x] Security risks assessed (see Security Considerations)
- [x] Effort estimated (xs/s/m/l/xl)

**Risks:**
uiconf aliases expose dataentryconfig types, which reach metamodel types; the pkg API snapshot records that and flags any drift (accepted in DEC-QN21QLD).

## Documentation Planning

- [x] ~~User-facing docs identified (skip if internal refactor)~~ (N/A: internal refactor)
- [x] ~~Docs-checklist will be created when entering implementation~~ (N/A: chore, no user-facing change)

**Documentation Impact:**
N/A - Internal change, no user-facing docs needed

## Design Review

- [x] Run `/design-review` before starting implementation
- [x] All critical/significant findings addressed in plan

**Design Review Findings:** Covered by the DEC-QN21QLD design review (14 review-responses on TKT-6VRU16Q, all addressed).
