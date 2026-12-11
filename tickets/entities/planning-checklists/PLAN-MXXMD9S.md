---
id: PLAN-MXXMD9S
type: planning-checklist
title: 'Planning: Split rela-docs'' browser capture from its scratch site'
started: "2026-12-11"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Understanding

- [x] Problem/requirements clearly understood
- [x] Scope defined (what's in/out documented below)
- [x] Acceptance criteria documented with specific test scenarios

**Scope:**
In: split `internal/docscapture` into a rela side (`internal/docssite`) and a
browser side that imports rela only through `pkg/`; move the rela-docs program
to `pkg/reladocs`. Out: moving any code to rela-deck (TKT-K1ZZX93 step 2).

**Acceptance Criteria:**
1. Manuals build as before, with screenshots (docssite capture tests).
2. `internal/docscapture` passes TestUIModuleImportsOnlyPkg.
3. Without a UI, screenshot{} fails with the reason (errNoUI).

## Research

- [x] ~~For larger features: run `/research` to create a structured research doc~~ (N/A: follows the existing pkg/relaserver pattern)
- [x] ~~Searched for existing libraries that solve this problem~~ (N/A: internal restructuring)
- [x] Checked codebase for similar patterns or reusable code
- [x] ~~Looked for reference implementations in other projects~~ (N/A: internal restructuring)
- [x] Reviewed relevant rela concepts for prior art

**Research Doc:** N/A

**Existing Solutions:**
`pkg/relaserver.Main` with `httpapi.WithUI(uihost.Builder)` is the same split
for the server: the program lives in `pkg/`, and a binary chooses the UI.

## Approach

- [x] Technical approach chosen and documented
- [x] Approach builds on existing patterns (not reinventing)
- [x] Alternatives considered (document why rejected)
- [x] Dependencies identified (packages, APIs, types)

**Technical Approach:**
`pkg/doccapture` holds the contract (`Shot`, `Annotation`, `RoleHeader`,
`RegionNames`, `Capturer`). `docssite.Capturer` acquires the scratch site and
passes its URL and a `Shot` to the browser. `pkg/reladocs.Main` takes
`WithUI` and `WithCapturer`. Alternative: move all of docscapture to the UI
module; rejected because the scratch site needs rela internals.

**Files to modify:**
`internal/docs`, `internal/docscapture`, `internal/docssite` (new),
`internal/docscli`, `pkg/doccapture` (new), `pkg/reladocs` (new),
`cmd/rela-docs`, `.go-arch-lint.yml`, `internal/archguard`.

## Security Considerations

- [x] Input sources identified (user input, config, external APIs)
- [x] Input validation approach defined (allowlist preferred over blocklist)
- [x] Security-sensitive operations identified (file access, auth, crypto)
- [x] Error handling doesn't leak sensitive information

**Input Sources & Validation:**
Manual files, as before. Region names are still checked against the closed
list before anything reaches the browser.

**Security-Sensitive Operations:**
The scratch site and its role header are unchanged; only their package moves.

## Test Plan

- [x] Test scenarios documented for each acceptance criterion
- [x] Edge cases identified and documented
- [x] Negative test cases defined (invalid input, error conditions)
- [x] Integration test approach defined (not just unit tests)

**Test Scenarios:**
1. docssite capture tests with Chrome and the built SPA.
2. archguard TestUIModuleImportsOnlyPkg.
3. `acquire` with needUI and no UI returns errNoUI.

**Edge Cases:**
A region in `RegionNames` with no selector (TestRegionsMatchVocabulary).

**Negative Tests:**
Unknown region names are refused (TestRegionVocabularyIsClosed).

## Risk Assessment

- [x] Technical risks assessed with mitigations
- [x] Security risks assessed (see Security Considerations)
- [x] Effort estimated (xs/s/m/l/xl)

**Risks:**
Moving files breaks the comment-body baseline; the moved files were cleaned
instead. Effort: m.

## Documentation Planning

- [x] ~~User-facing docs identified (skip if internal refactor)~~ (N/A: internal refactor)
- [x] ~~Docs-checklist will be created when entering implementation~~ (N/A: chore)

**Documentation Impact:**
- [x] N/A - Internal change, no user-facing docs needed

## Design Review

- [x] Run `/design-review` before starting implementation
- [x] All critical/significant findings addressed in plan

**Design Review Findings:** RR-LGHNWTI, RR-HK349TS, RR-EJEHA2K (from the
TKT-K1ZZX93 design review)
