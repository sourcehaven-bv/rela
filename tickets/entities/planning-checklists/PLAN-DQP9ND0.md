---
id: PLAN-DQP9ND0
type: planning-checklist
title: 'Planning: Run the remaining backend-agnostic tests on postgres'
started: "2026-12-15"
completed: "2026-12-15"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Understanding

- [x] Problem/requirements clearly understood
- [x] Scope defined (what's in/out documented below)
- [x] Acceptance criteria documented with specific test scenarios

**Scope:** see TKT-IXYJ6MB. Test files only; no production code, no CI change.
`internal/dataentrywire/relation_rules_test.go` is out of scope until PR 445
merges.

**Acceptance Criteria:**
1. Every test file that excludes postgres is listed in the ticket with its
group.
2. The converted tests pass with `-tags postgres` and
`RELA_TEST_DATABASE_REQUIRED=1`, with `-tags sqlite`, and on the default build.

## Research

- [x] ~~For larger features: run `/research`~~ (N/A: test change)
- [x] ~~Searched for existing libraries that solve this problem~~ (N/A: the repo
has its own helpers)
- [x] Checked codebase for similar patterns or reusable code
- [x] ~~Looked for reference implementations in other projects~~ (N/A: test
change)
- [x] Reviewed relevant rela concepts for prior art

**Research Doc:** N/A

**Existing Solutions:** `backendtest.DSN` and `backendtest.Options` give each
test its own schema on postgres. `appbuildOnDisk` already passes the DSN.
TKT-4WP8O8J did the same for the remote MCP tests.

## Approach

- [x] Technical approach chosen and documented
- [x] Approach builds on existing patterns (not reinventing)
- [x] Alternatives considered (document why rejected)
- [x] Dependencies identified (packages, APIs, types)

**Technical Approach:** first remove every tag and run the tests on postgres to
see which fail and why. Then seed fixtures through `store.Store` after the build
(`seedEntity`, `seedRelation`), pass the backend to setups that had none, and
keep or restore the tag where a test is about one build.

Alternative: parse the markdown fixtures and store them. Rejected, because plain
Go values are easier to read and check.

**Files to modify:** the files listed in TKT-IXYJ6MB.

## Security Considerations

- [x] ~~Input sources identified~~ (N/A: test code only)
- [x] ~~Input validation approach defined~~ (N/A: test code only)
- [x] Security-sensitive operations identified (file access, auth, crypto)
- [x] ~~Error handling doesn't leak sensitive information~~ (N/A: test code
only)

**Security-Sensitive Operations:** most converted tests check read gates and
field redaction. No assertion may change or get weaker.

## Test Plan

- [x] Test scenarios documented for each acceptance criterion
- [x] Edge cases identified and documented
- [x] Negative test cases defined (invalid input, error conditions)
- [x] Integration test approach defined (not just unit tests)

**Test Scenarios:** the commands under Acceptance Criteria, then the whole
packages on each build.

**Edge Cases:** a missing database must fail, not skip:
`RELA_TEST_DATABASE_REQUIRED=1`. A startup warning must be read from a second
build over the same backend, because seeding needs a first build.

**Negative Tests:** the files already hold them: hidden fields, hidden rows and
refused writes.

## Risk Assessment

- [x] Technical risks assessed with mitigations
- [x] Security risks assessed (see Security Considerations)
- [x] Effort estimated (xs/s/m/l/xl)

**Risks:** a fixture that differs from the file it replaces would make a test
prove less. Mitigation: a review compares each fixture with its replacement.

## Documentation Planning

- [x] ~~User-facing docs identified~~ (N/A: test code only)
- [x] ~~Docs-checklist will be created when entering implementation~~ (N/A:
test code only)

**Documentation Impact:** none.

## Design Review

- [x] ~~Run `/design-review` before starting implementation~~ (N/A: test code
only; it follows TKT-4WP8O8J)
- [x] ~~All critical/significant findings addressed in plan~~ (N/A: no design
review)
