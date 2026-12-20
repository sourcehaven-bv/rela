---
id: PLAN-U5LEQHZ
type: planning-checklist
title: 'Planning: Pin windowed query reads against full reads on sqlite and postgres'
started: "2026-12-20"
completed: "2026-12-20"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Understanding

- [x] Problem/requirements clearly understood
- [x] Scope defined (what's in/out documented below)
- [x] Acceptance criteria documented with specific test scenarios

**Scope:** In: run the firstN-versus-full-read comparison on sqlitestore and
pgstore, and add faced-type cases under a ranked world on every backend. Out:
changes to `firstNByTypes` itself.

**Acceptance Criteria:**
1. `TestFirstN_SameLeadingRowsAsAFullRead` passes on memstore, and its `_SQLite` and `_Postgres` twins pass.
2. The table includes a faced type under a ranked world (draft over published, fallback exclude), and compares ids and faces.

## Research

- [x] ~~For larger features: run `/research`~~ (N/A: tests only)
- [x] ~~Searched for existing libraries~~ (N/A: tests only)
- [x] Checked codebase for similar patterns or reusable code
- [x] ~~Looked for reference implementations in other projects~~ (N/A: tests only)
- [x] Reviewed relevant rela concepts for prior art

**Research Doc:** N/A

**Existing Solutions:** `listpushdown_scope_{sqlite,postgres}_test.go` already
run httpapi comparisons on both SQL backends with `sqliteStore` and
`conflictTestSchema` + `openPGStore`.

## Approach

- [x] Technical approach chosen and documented
- [x] Approach builds on existing patterns (not reinventing)
- [x] Alternatives considered (document why rejected)
- [x] Dependencies identified (packages, APIs, types)

**Technical Approach:** Move the test body into `assertFirstNLeadingRows(t, base
store.Store)`, add faced rows and a ranked-world context, and call it from the
memstore test and from build-tagged sqlite and postgres tests. Alternative
(store-level window test only) rejected: `storetest` already pins the window;
the gap is the growing windows plus the Go post-filter in `firstNByTypes`.

**Files to modify:** internal/httpapi/nextaction_budget_test.go,
listpushdown_scope_sqlite_test.go, listpushdown_scope_postgres_test.go.

## Security Considerations

- [x] Input sources identified (user input, config, external APIs)
- [x] Input validation approach defined (allowlist preferred over blocklist)
- [x] Security-sensitive operations identified (file access, auth, crypto)
- [x] Error handling doesn't leak sensitive information

**Input Sources & Validation:** N/A: test code only.

**Security-Sensitive Operations:** The comparison runs under the ACL gate
(member-of role), so gated reads are covered.

## Test Plan

- [x] Test scenarios documented for each acceptance criterion
- [x] Edge cases identified and documented
- [x] Negative test cases defined (invalid input, error conditions)
- [x] Integration test approach defined (not just unit tests)

**Test Scenarios:** the eight table cases on three backends.

**Edge Cases:** first type runs out; fewer matches than n; faced id with only a
published face.

**Negative Tests:** a backend whose windowed and full reads order rows
differently fails the equality.

## Risk Assessment

- [x] Technical risks assessed with mitigations
- [x] Security risks assessed (see Security Considerations)
- [x] Effort estimated (xs/s/m/l/xl)

**Risks:** none beyond test runtime. Effort: s.

## Documentation Planning

- [x] ~~User-facing docs identified~~ (N/A: tests only)
- [x] ~~Docs-checklist will be created when entering implementation~~ (N/A: chore)

**Documentation Impact:** N/A - Internal change, no user-facing docs needed

## Design Review

- [x] ~~Run `/design-review` before starting implementation~~ (N/A: tests only)
- [x] ~~All critical/significant findings addressed in plan~~ (N/A: no design review run)

**Design Review Findings:** none
