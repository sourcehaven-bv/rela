---
id: PLAN-DWMX9M1
type: planning-checklist
title: 'Planning: Run the remote MCP wiring tests on postgres'
started: "2026-12-14"
completed: "2026-12-14"
status: done
---

## Understanding

- [x] Problem/requirements clearly understood
- [x] Scope defined (what's in/out documented below)
- [x] Acceptance criteria documented with specific test scenarios

**Scope:** see TKT-4WP8O8J. Test files only; no production code, no CI change.

**Acceptance Criteria:**
1. The six files run and pass on the postgres build: `go test -race -tags
postgres` on `internal/dataentrywire` and `internal/mcpwire`, with
`RELA_TEST_DATABASE_REQUIRED=1` so that a skip is a failure.
2. They pass on the default and sqlite builds: the same packages without the tag
and with `-tags sqlite`.

## Research

- [x] ~~For larger features: run `/research`~~ (N/A: small test change)
- [x] ~~Searched for existing libraries that solve this problem~~ (N/A: the repo
has its own helper)
- [x] Checked codebase for similar patterns or reusable code
- [x] ~~Looked for reference implementations in other projects~~ (N/A: small test
change)
- [x] Reviewed relevant rela concepts for prior art

**Existing Solutions:** `backendtest.DSN` gives each test its own schema on the
postgres build and returns an empty string on the others. `newWiredApp` in
`internal/dataentrywire/wire_test.go` already uses it (BUG-TDQ7T2D).

## Approach

- [x] Technical approach chosen and documented
- [x] Approach builds on existing patterns (not reinventing)
- [x] Alternatives considered (document why rejected)
- [x] Dependencies identified (packages, APIs, types)

**Technical Approach:** one helper, `projectServices`, writes the project files
and builds the services with `DatabaseURL: backendtest.DSN(t)`. It replaces five
copies of that setup. `internal/mcpwire/flows_test.go` gets only the URL. The build
tags are removed. The tests already seed entities through the store.

Alternative: keep the five copies and add the URL to each. Rejected, because the
next copy would leave it out again.

**Files to modify:** `internal/dataentrywire/remote_mcp_*_test.go`,
`internal/mcpwire/flows_test.go`.

## Security Considerations

- [x] ~~Input sources identified~~ (N/A: test code only)
- [x] ~~Input validation approach defined~~ (N/A: test code only)
- [x] Security-sensitive operations identified (file access, auth, crypto)
- [x] ~~Error handling doesn't leak sensitive information~~ (N/A: test code only)

**Security-Sensitive Operations:** the tests check read and write access through
the remote MCP server. No assertion may change or get weaker.

## Test Plan

- [x] Test scenarios documented for each acceptance criterion
- [x] Edge cases identified and documented
- [x] Negative test cases defined (invalid input, error conditions)
- [x] Integration test approach defined (not just unit tests)

**Test Scenarios:** the commands under Acceptance Criteria.

**Edge Cases:** a missing database must fail in CI, not skip.
`RELA_TEST_DATABASE_REQUIRED` does that.

**Negative Tests:** the files already hold them: a refused field write, a face
the caller may not read, and flow calls without an identity.

## Risk Assessment

- [x] Technical risks assessed with mitigations
- [x] Security risks assessed (see Security Considerations)
- [x] Effort estimated (xs/s/m/l/xl)

**Risks:** more database connections in the "wiring" part. It runs one package
at a time, and each test closes its services.

## Documentation Planning

- [x] ~~User-facing docs identified~~ (N/A: test code only)
- [x] ~~Docs-checklist will be created when entering implementation~~ (N/A: test
code only)

**Documentation Impact:** none.

## Design Review

- [x] ~~Run `/design-review` before starting implementation~~ (N/A: test code
only, and it follows the pattern of BUG-TDQ7T2D)
- [x] ~~All critical/significant findings addressed in plan~~ (N/A: no design
review)
