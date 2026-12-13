---
id: PLAN-LGSB5D1
type: planning-checklist
title: 'Planning: Split updates and deletes into prepare, write and follow-up'
started: "2026-12-13"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Understanding

- [x] Problem/requirements clearly understood
- [x] Scope defined (what's in/out documented below)
- [x] Acceptance criteria documented with specific test scenarios

**Scope:**

In: the phases of an update and of the family, soft and face delete, in
`internal/entitymanager`. Out: any caller that combines phases (TKT-A00VEE0),
creates and relation replaces, which are split already.

**Acceptance Criteria:**

1. Every update and delete behaves as before. Test: the existing tests of the package and of its callers pass without a change, apart from the read gate guard.
2. The phases can run apart: what one phase hands to the next is in a struct, except the ctx and the commit operation that `write` returns.
3. The read gate guard still covers every phase that asks the ACL. Test: `TestAuthorizeAndAuditFollowsReadGate`.

## Research

- [x] ~~For larger features: run `/research`~~ (N/A: internal split)
- [x] ~~Searched for existing libraries~~ (N/A: own write pipeline)
- [x] Checked codebase for similar patterns or reusable code
- [x] ~~Looked for reference implementations~~ (N/A: own write pipeline)
- [x] Reviewed relevant rela concepts for prior art

**Research Doc:** N/A

**Existing Solutions:** `relationReplace` (`cardinality.go`) and the create path (`prepareCreate`, `createCore`, `finishCreate`) have these phases already.

## Approach

- [x] Technical approach chosen and documented
- [x] Approach builds on existing patterns (not reinventing)
- [x] Alternatives considered (document why rejected)
- [x] Dependencies identified (packages, APIs, types)

**Technical Approach:**

- `updateWork`: `compute`, `judgeFinal`, `write`, `followUp`. `updateCore` runs them in order.
- `deletion` interface: `guardDelete`, `writeDelete`, `undoDelete`, `recordDelete`, with one implementation per kind of delete. `runDeletion` runs them in one transaction.

Rejected: running whole writes inside an outer transaction. Save hooks refuse to
run there, and versions would survive a rollback.

**Files to modify:**

- `internal/entitymanager/manager.go`, `softdelete.go`: call the phases
- `internal/entitymanager/update_phases.go`, `delete_phases.go`: new

## Security Considerations

- [x] Input sources identified (user input, config, external APIs)
- [x] Input validation approach defined (allowlist preferred over blocklist)
- [x] Security-sensitive operations identified (file access, auth, crypto)
- [x] Error handling doesn't leak sensitive information

**Input Sources & Validation:** No new input.

**Security-Sensitive Operations:** The order of read gate, ACL, channel guard and
transaction stays the same. The guard matches by name, and the phases
that ask the ACL have names that no unrelated function uses.

## Test Plan

- [x] Test scenarios documented for each acceptance criterion
- [x] Edge cases identified and documented
- [x] Negative test cases defined (invalid input, error conditions)
- [x] Integration test approach defined (not just unit tests)

**Test Scenarios:** The existing suites, also with sqlite and postgres.

**Edge Cases:** A failed write with a joined replace; a partial delete on a store without rollback; a cascade that fails after the commit.

**Negative Tests:** Covered by the existing refusal tests.

## Risk Assessment

- [x] Technical risks assessed with mitigations
- [x] Security risks assessed (see Security Considerations)
- [x] Effort estimated (xs/s/m/l/xl)

**Risks:** An error path that skips a follow-up or an undo. An independent review compares old and new code path by path. Effort: m.

## Documentation Planning

For enhancements: identify what documentation needs updating.

- [x] ~~User-facing docs identified~~ (N/A: internal refactor)
- [x] ~~Docs-checklist will be created when entering implementation~~ (N/A: internal refactor)

**Documentation Impact:** N/A

## Design Review

- [x] Run `/design-review` before starting implementation: the design review of TKT-A00VEE0 judged this split
- [x] All critical/significant findings addressed in plan

**Design Review Findings:** none open for the split
