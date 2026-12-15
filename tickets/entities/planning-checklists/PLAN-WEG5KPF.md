---
id: PLAN-WEG5KPF
type: planning-checklist
title: 'Planning: Correct the analyze exit codes in the testing guide'
started: "2026-12-15"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Understanding

- [x] Problem/requirements clearly understood
- [x] Scope defined (what's in/out documented below)
- [x] Acceptance criteria documented with specific test scenarios

**Scope:** the "Exit codes" section of the testing guide and the GitHub Actions example later in the same guide. No change to Go code.
<!-- Document explicitly what IS and IS NOT in scope -->

**Acceptance Criteria:**
<!-- Each criterion must have a concrete test scenario -->
1. The guide states which analyze checks exit with 2 for an unreadable entity file and for an unreadable relation file.
2. Both CI examples fail when `rela analyze` exits with a code other than 0.

## Research

- [x] ~~For larger features: run `/research` to create a structured research doc~~ (N/A: docs fix)
- [x] ~~Searched for existing libraries that solve this problem~~ (N/A: docs change)
- [x] Checked codebase for similar patterns or reusable code
- [x] ~~Looked for reference implementations in other projects~~ (N/A: docs change)
- [x] ~~Reviewed relevant rela concepts for prior art~~ (N/A: docs change)

**Research Doc:** <!-- Link RES-xxxx if created, or N/A for small changes -->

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

**Technical Approach:** run each analyze check on scratch projects with an unparsable entity file and with an unparsable relation file, then write the guide to the observed exit codes and statuses. The examples use `set -o pipefail` and keep the exit code next to the status.
<!-- Document the approach with enough detail that implementation is mechanical -->

**Files to modify:** `docs-project/entities/guides/GUIDE-testing.md`, and `docs/testing.md` through `just docs`
<!-- List specific files that will change -->

## Security Considerations

- [x] ~~Input sources identified (user input, config, external APIs)~~ (N/A: no code change)
- [x] ~~Input validation approach defined (allowlist preferred over blocklist)~~ (N/A: no input)
- [x] ~~Security-sensitive operations identified (file access, auth, crypto)~~ (N/A: none)
- [x] ~~Error handling doesn't leak sensitive information~~ (N/A: no code change)

**Input Sources & Validation:**
<!-- For each input: source, validation approach, what happens on invalid input -->

**Security-Sensitive Operations:**
<!-- List operations and how they're protected -->

## Test Plan

- [x] Test scenarios documented for each acceptance criterion
- [x] ~~Edge cases identified and documented~~ (N/A: no code change)
- [x] ~~Negative test cases defined (invalid input, error conditions)~~ (N/A: no code change)
- [x] ~~Integration test approach defined (not just unit tests)~~ (N/A: no behaviour change)

**Test Scenarios:**
<!-- Map each acceptance criterion to how it will be tested -->

**Edge Cases:**
<!-- List specific edge cases and expected behavior. Consider:
- Empty/null/missing values
- Boundary values (0, -1, MAX_INT)
- Special characters, unicode, null bytes
- Concurrent access
- Resource exhaustion
-->

**Negative Tests:**
<!-- What should fail? How should it fail? -->

## Risk Assessment

- [x] Technical risks assessed with mitigations
- [x] Security risks assessed (see Security Considerations)
- [x] Effort estimated (xs/s/m/l/xl)

**Risks:** none; effort xs.
<!-- List risks and how they will be mitigated -->

## Documentation Planning

For enhancements: identify what documentation needs updating.

- [x] User-facing docs identified (skip if internal refactor)
- [x] ~~Docs-checklist will be created when entering implementation~~ (N/A: chore; the docs change is the ticket itself)

**Documentation Impact:**
<!-- Which docs need updating? Check all that apply:
- [x] docs/metamodel.md - New metamodel features
- [x] docs/cli-reference.md - New/changed commands
- [x] docs/data-entry.md - UI changes
- [x] AGENTS.md - New patterns or conventions
- [x] README.md - Project-level changes
- [x] N/A - Internal change, no user-facing docs needed
-->

## Design Review

- [x] ~~Run `/design-review` before starting implementation~~ (N/A: docs-only change)
- [x] ~~All critical/significant findings addressed in plan~~ (N/A: docs-only change)

**Design Review Findings:** <!-- List review-response IDs, e.g., RR-xxxx -->
