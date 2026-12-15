---
id: IMPL-H4766PX
type: implementation-checklist
title: 'Implementation: Proposals follow deletes, purges and renames'
started: "2026-12-14"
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

- [x] ~~Feature manually tested end-to-end~~ (N/A: no production wiring yet; TKT-45J3MAF turns the store on. The appbuild tests run the hooks and the sweep through the real wiring on fs, SQLite and Postgres)
- [x] Each acceptance criterion verified with test scenario from planning
- [x] ~~Edge cases manually verified~~ (N/A: covered by automated tests, see evidence)

**Verification Evidence:**
- Hooks: hard delete, purge, history purge, rename, face move, conversion swap and chain, migrations and adopt-face erase or follow the proposals (`TestProposals_FollowTheManager`, `TestMigration_ProposalsFollow`, `TestAdopt_ProposalsFollow`, conformance `EraseOneState`, `MoveFace`, `SwapFaces`, `MoveKeepsTheSize`).
- Sweep: two looks, retired ids, a day's wait without them, journal replay, held rows, repeated ticks in the leader (`TestSweeper_*`, `TestProposalSweep_*`, `TestJournal_*`).
- Hidden looks deleted after every erasure order (`TestHiddenLooksDeleted`); no deadlock between append and hooks (`TestLocks_*`).
- Full run on 2026-12-15: comment-body, comment-lint, arch-lint, golangci-lint on default/sqlite/postgres tags, plimsoll, lint-md clean; default, SQLite and Postgres suites of store, entitymanager, appbuild, cli, dataentrywire, scheduler, mcp, datamigration, proposals, comments, tenant pass.
- A code review, a security review and a recheck of each; all 24 findings are review responses on the ticket.

## Quality

- [x] Code follows project patterns (check similar code)
- [x] Checked for DRY opportunities — repeated literals, expressions, or
patterns extracted to a helper / constant / type where it sharpens the contract
(don't extract for its own sake; AGENTS.md "three similar lines is better than a
premature abstraction" still holds)
- [x] No security issues introduced
- [x] No silent failures (errors logged AND returned)
- [x] No debug code left behind
