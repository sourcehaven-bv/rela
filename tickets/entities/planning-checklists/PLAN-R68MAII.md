---
id: PLAN-R68MAII
type: planning-checklist
title: 'Planning: Correct the CheckProjectNotExposed godoc on which secrets files it checks'
started: "2026-12-15"
status: done
completed: "2026-12-15"
---



## Understanding

- [x] Problem/requirements clearly understood
- [x] Scope defined (what's in/out documented below)
- [x] Acceptance criteria documented with specific test scenarios

**Scope:** In: the `CheckProjectNotExposed` godoc. Out: behaviour.


**Acceptance Criteria:**

1. The godoc names `.rela/secrets.yaml` and the systemd credential and does not say "active". Test: read the diff.
2. No other comment or doc has the wording. Test: grep for the phrase.

## Research

- [x] For larger features: run `/research` to create a structured research doc
- [x] Searched for existing libraries that solve this problem
- [x] Checked codebase for similar patterns or reusable code
- [x] Looked for reference implementations in other projects
- [x] Reviewed relevant rela concepts for prior art

**Research Doc:** N/A

**Existing Solutions:** `secrets.ProjectFiles` godoc already describes both files.


## Approach

- [x] Technical approach chosen and documented
- [x] Approach builds on existing patterns (not reinventing)
- [x] Alternatives considered (document why rejected)
- [x] Dependencies identified (packages, APIs, types)

**Technical Approach:** Replace "the project's active secrets file" with "a secrets file of the project (.rela/secrets.yaml or the systemd credential)".


**Files to modify:** `internal/cmdexec/sandbox_options.go`


## Security Considerations

- [x] Input sources identified (user input, config, external APIs)
- [x] Input validation approach defined (allowlist preferred over blocklist)
- [x] Security-sensitive operations identified (file access, auth, crypto)
- [x] Error handling doesn't leak sensitive information

**Input Sources & Validation:** None.


**Security-Sensitive Operations:** None.


## Test Plan

- [x] Test scenarios documented for each acceptance criterion
- [x] Edge cases identified and documented
- [x] Negative test cases defined (invalid input, error conditions)
- [x] Integration test approach defined (not just unit tests)

**Test Scenarios:** Read the diff; run comment-lint and lint.


**Edge Cases:** None.


**Negative Tests:** None.


## Risk Assessment

- [x] Technical risks assessed with mitigations
- [x] Security risks assessed (see Security Considerations)
- [x] Effort estimated (xs/s/m/l/xl)

**Risks:** None; a comment changes.


## Documentation Planning

For enhancements: identify what documentation needs updating.

- [x] User-facing docs identified (skip if internal refactor)
- [x] Docs-checklist will be created when entering implementation

**Documentation Impact:** N/A


## Design Review

- [x] Run `/design-review` before starting implementation
- [x] All critical/significant findings addressed in plan

**Design Review Findings:** None; comment-only change.
