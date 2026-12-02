---
id: PLAN-BW2W7UO
type: planning-checklist
title: 'Planning: Move apiwire to pkg/apiwire'
started: "2026-12-01"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Understanding

- [x] Problem/requirements clearly understood
- [x] Scope defined (what's in/out documented below)
- [x] Acceptance criteria documented with specific test scenarios

**Scope:**
In: move internal/apiwire/v1 to pkg/apiwire/v1, update importers and config, add the pkg API snapshot test. Out: uihost, facade, arch-lint pin (later PRs of DEC-QN21QLD).

**Acceptance Criteria:**
1. No `internal/apiwire` import remains: `go build` with all tags.
2. TestPkgAPISnapshot passes and fails on an API change (verified by editing a field locally).

## Research

- [x] For larger features: run `/research` to create a structured research doc (RES-68C6YOQ)
- [x] ~~Searched for existing libraries that solve this problem~~ (N/A: package move; apidiff considered, a go/types snapshot avoids a new dependency)
- [x] Checked codebase for similar patterns or reusable code
- [x] ~~Looked for reference implementations in other projects~~ (N/A: mechanical move)
- [x] Reviewed relevant rela concepts for prior art

**Research Doc:** RES-68C6YOQ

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

**Technical Approach:**
git mv, rewrite import paths, goimports. Snapshot test in internal/archguard loads export data via `go list -export` and dumps exported objects plus every reached named type.

**Files to modify:**
pkg/apiwire/v1/*, importers in internal/httpapi, internal/dataentry, internal/openapi, internal/reconclient; .go-arch-lint.yml; frontend comments; tools/commentbody/baseline.json; internal/archguard/pkgapi_test.go and testdata.

## Security Considerations

- [x] Input sources identified (user input, config, external APIs)
- [x] Input validation approach defined (allowlist preferred over blocklist)
- [x] Security-sensitive operations identified (file access, auth, crypto)
- [x] Error handling doesn't leak sensitive information

**Input Sources & Validation:**
None new: no runtime behaviour changes.

**Security-Sensitive Operations:**
None. The wire types are already public over HTTP.

## Test Plan

- [x] Test scenarios documented for each acceptance criterion
- [x] Edge cases identified and documented
- [x] Negative test cases defined (invalid input, error conditions)
- [x] Integration test approach defined (not just unit tests)

**Test Scenarios:**
Build on default, headless, sqlite, postgres tags; full go test; snapshot test.

**Edge Cases:**
A golden file for a deleted package fails the test; a missing golden file fails with the update command.

**Negative Tests:**
An API change without updated golden fails with the first differing line.

## Risk Assessment

- [x] Technical risks assessed with mitigations
- [x] Security risks assessed (see Security Considerations)
- [x] Effort estimated (xs/s/m/l/xl)

**Risks:**
Missed reference in a tagged build: build all tag sets. Effort s.

## Documentation Planning

For enhancements: identify what documentation needs updating.

- [x] ~~User-facing docs identified~~ (N/A: internal refactor)
- [x] ~~Docs-checklist will be created when entering implementation~~ (N/A: chore)

**Documentation Impact:** N/A, internal move; the decision documents the pkg policy.
<!-- Which docs need updating? Check all that apply:
- [x] docs/metamodel.md - New metamodel features
- [x] docs/cli-reference.md - New/changed commands
- [x] docs/data-entry.md - UI changes
- [x] AGENTS.md - New patterns or conventions
- [x] README.md - Project-level changes
- [x] N/A - Internal change, no user-facing docs needed
-->

## Design Review

- [x] Run `/design-review` before starting implementation
- [x] All critical/significant findings addressed in plan

**Design Review Findings:** recorded as review-responses on this ticket (cranky and security reviewers on DEC-QN21QLD); all addressed in the decision.
