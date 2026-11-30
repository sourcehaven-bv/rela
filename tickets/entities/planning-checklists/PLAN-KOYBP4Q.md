---
id: PLAN-KOYBP4Q
type: planning-checklist
title: 'Planning: Document before-save hooks'
started: "2026-11-30"
completed: "2026-11-30"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Understanding

- [x] Problem/requirements clearly understood
- [x] Scope defined (what's in/out documented below)
- [x] Acceptance criteria documented with specific test scenarios

**Scope:** In: the flows, Lua scripting and hooks guides in `docs-project/`,
regenerated into `docs/`. Out: code.

**Acceptance Criteria:**
1. `docs/flows.md` has a `hooks:` section with order, skipped paths and load checks.
2. `docs/lua-scripting.md` has the hook mode: removed functions, RE2 helpers, caps, deadline, string inputs and nil.
3. Security notes on disclosure and memory.
4. Three recipes on the hooks page, run in a scratch project.
5. Changelog: the release changelog is generated from the PR titles (site/hooks/changelog.py), so the PR title is the entry.

## Research

- [x] For larger features: run `/research` to create a structured research doc
- [x] Searched for existing libraries that solve this problem
- [x] Checked codebase for similar patterns or reusable code
- [x] Looked for reference implementations in other projects
- [x] Reviewed relevant rela concepts for prior art

**Research Doc:** RES-CMIRNKV

**Existing Solutions:** The existing guide structure and the hooks recipes page.

## Approach

- [x] Technical approach chosen and documented
- [x] Approach builds on existing patterns (not reinventing)
- [x] Alternatives considered (document why rejected)
- [x] Dependencies identified (packages, APIs, types)

**Technical Approach:** Edit the guide entities, run `just docs`, run each
recipe against a binary built from the branch.

**Files to modify:**
`docs-project/entities/guides/GUIDE-{flows,lua-scripting,hooks}.md` and the
generated `docs/`.

## Security Considerations

- [x] Input sources identified (user input, config, external APIs)
- [x] Input validation approach defined (allowlist preferred over blocklist)
- [x] Security-sensitive operations identified (file access, auth, crypto)
- [x] Error handling doesn't leak sensitive information

**Input Sources & Validation:** None (documentation).

**Security-Sensitive Operations:** None (documentation).

## Test Plan

- [x] Test scenarios documented for each acceptance criterion
- [x] Edge cases identified and documented
- [x] Negative test cases defined (invalid input, error conditions)
- [x] Integration test approach defined (not just unit tests)

**Test Scenarios:** Run the three recipes with `rela create`/`rela update` in a
scratch project.

**Edge Cases:** A recipe whose RE2 escape differs from Lua patterns.

**Negative Tests:** The refusal recipe returns an error.

## Risk Assessment

- [x] Technical risks assessed with mitigations
- [x] Security risks assessed (see Security Considerations)
- [x] Effort estimated (xs/s/m/l/xl)

**Risks:** Docs drift from the code; mitigated by running the recipes. Effort s.

## Documentation Planning

- [x] User-facing docs identified (skip if internal refactor)
- [x] Docs-checklist will be created when entering implementation

**Documentation Impact:** This ticket is the documentation.

## Design Review

- [x] Run `/design-review` before starting implementation
- [x] All critical/significant findings addressed in plan

**Design Review Findings:** Two design reviews are recorded in RES-CMIRNKV
(findings C1 to C11); this plan follows the revised Option C.
