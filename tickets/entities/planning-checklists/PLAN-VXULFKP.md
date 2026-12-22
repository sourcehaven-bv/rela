---
id: PLAN-VXULFKP
type: planning-checklist
title: 'Planning: Test the ACL checks that mutation testing found unguarded'
started: "2026-12-22"
completed: "2026-12-22"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Understanding

- [x] Problem/requirements clearly understood
- [x] Scope defined (what's in/out documented below)
- [x] Acceptance criteria documented with specific test scenarios

**Scope:**

In: tests in `internal/acl` for the four mutants named in the ticket. Out: other
survivors, and the scheduled sweep, which gets its own ticket.

**Acceptance Criteria:**

1. Each of the four mutants, applied alone, makes a new test fail.
2. The package passes without a mutant.

## Research

- [x] ~~For larger features: run `/research` to create a structured research doc~~ (N/A: small test-only change)
- [x] ~~Searched for existing libraries that solve this problem~~ (N/A: no library needed)
- [x] Checked codebase for similar patterns or reusable code
- [x] ~~Looked for reference implementations in other projects~~ (N/A: test-only change)
- [x] Reviewed relevant rela concepts for prior art

**Research Doc:**

N/A

**Existing Solutions:**

The tests reuse `newRowWorld` and `rowRequest` in `rowgrant_test.go` and
`mustPolicy` in `ceilingcompile_test.go`.

## Approach

- [x] Technical approach chosen and documented
- [x] Approach builds on existing patterns (not reinventing)
- [x] Alternatives considered (document why rejected)
- [x] Dependencies identified (packages, APIs, types)

**Technical Approach:**

Table tests. The row-grant cases go through `Request.AuthorizeWrite`. Every type
has the same condition and it holds on every row, so a refusal comes from the
verb, type or face.

**Files to modify:**

`internal/acl/rowgrant_test.go`, `internal/acl/ceilingcompile_test.go`

## Security Considerations

- [x] ~~Input sources identified (user input, config, external APIs)~~ (N/A: no production code changes)
- [x] ~~Input validation approach defined (allowlist preferred over blocklist)~~ (N/A: no production code changes)
- [x] ~~Security-sensitive operations identified (file access, auth, crypto)~~ (N/A: no production code changes)
- [x] ~~Error handling doesn't leak sensitive information~~ (N/A: no production code changes)

**Input Sources & Validation:**

N/A

**Security-Sensitive Operations:**

N/A

## Test Plan

- [x] Test scenarios documented for each acceptance criterion
- [x] Edge cases identified and documented
- [x] Negative test cases defined (invalid input, error conditions)
- [x] Integration test approach defined (not just unit tests)

**Test Scenarios:**

Apply each mutant with `go test -overlay` and read which cases fail.

**Edge Cases:**

Two types that share one condition text; a bare entry on a named face; a role
that holds none of the allowlisted permissions.

**Negative Tests:**

Most cases assert a refusal. Each verb also has a case that must be allowed, so
the refusals are not vacuous.

## Risk Assessment

- [x] Technical risks assessed with mitigations
- [x] Security risks assessed (see Security Considerations)
- [x] Effort estimated (xs/s/m/l/xl)

**Risks:**

The new fixtures could change other tests that use `newRowWorld`. The package
run covers that.

## Documentation Planning

For enhancements: identify what documentation needs updating.

- [x] ~~User-facing docs identified (skip if internal refactor)~~ (N/A: test-only change)
- [x] ~~Docs-checklist will be created when entering implementation~~ (N/A: test-only change)

**Documentation Impact:**

N/A: internal change.

## Design Review

- [x] ~~Run `/design-review` before starting implementation~~ (N/A: test-only change; the code review covers it)
- [x] ~~All critical/significant findings addressed in plan~~ (N/A: no design review for a test-only change)

**Design Review Findings:**

N/A
