---
id: IMPL-APIQNNX
type: implementation-checklist
title: 'Implementation: Stale proposals and conflict resolution'
started: "2026-12-15"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Development

- [x] Unit tests written for new code
- [x] Integration tests written (test full flow, not just units)
- [x] Happy path implemented
- [x] Edge cases from planning handled
- [x] Error handling in place (errors surfaced, not swallowed)

## Test Quality

- [x] Using fixture builders or factories for test data
- [x] No hardcoded values in assertions when object is in scope
- [x] Only specifying values that matter for the test
- [x] Interpolated values constructed from objects, not hardcoded
- [x] Property comparisons use original object, not hardcoded strings

## Manual Verification

- [x] ~~Feature manually tested end-to-end~~ (N/A: no route or screen yet; TKT-45J3MAF and TKT-31MK2KR add them. Resolve runs end to end through the proposer on kv and Postgres)
- [x] Each acceptance criterion verified with test scenario from planning
- [x] ~~Edge cases manually verified~~ (N/A: covered by automated tests, see evidence)

**Verification Evidence:**
- Check: per-state tests on a selection, chains, masking of hidden properties and body, no audit record, no raw version in any result (`changeset_check_test.go`), on every backend.
- Resolutions: version binding, a second reviewer applying, a concurrent change on a row the resolution left unwritten, keep-live and take-proposed (`changeset_check_test.go`, `internal/proposer/resolve_test.go`, `resolve_postgres_test.go`).
- Store: `ResolveOp` conformance on kv and Postgres; edits and erasure clear resolutions; a client cannot set them.
- bodyhunk: tables, caps, line endings, 99.6% coverage, two fuzz targets (30 s each, no failures), worst-case and repetitive benchmarks.
- Lifetimes: metamodel load and caps; a reload applies to the next changeset (`TestReassembly_ReadsProposalLifetimes`).
- Build and vet on default, sqlite and postgres; tests of entitymanager, proposals, proposer, appbuild, mcp, dataentrywire, httpapi, affordances, canonical, bodyhunk and audit pass; lint 0 issues; comment-lint, comment-body, arch-lint and plimsoll pass.
- Code review and security review with a recheck of each; all findings are review responses on the ticket.

## Quality

- [x] Code follows project patterns (check similar code)
- [x] Checked for DRY opportunities — repeated literals, expressions, or
patterns extracted to a helper / constant / type where it sharpens the contract
(don't extract for its own sake; AGENTS.md "three similar lines is better than a
premature abstraction" still holds)
- [x] No security issues introduced
- [x] No silent failures (errors logged AND returned)
- [x] No debug code left behind
