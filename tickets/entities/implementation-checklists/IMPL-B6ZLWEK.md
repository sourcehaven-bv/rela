---
id: IMPL-B6ZLWEK
type: implementation-checklist
title: 'Implementation: Changeset store on, and read routes'
started: "2026-12-16"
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

- [x] Feature tested end to end (remote MCP propose, then `/mine` over HTTP, in dataentrywire)
- [x] Each acceptance criterion verified with test scenario from planning
- [x] ~~Edge cases manually verified~~ (N/A: covered by automated tests, see evidence)

**Verification Evidence:**
- Store on in every assembly, one per tenant, kept on reassembly and Configure save, off without a cache dir or on a non-pgstore build (logged once): appbuild and relaserver tests.
- Held ids on the transaction: pool-of-one deadline test on Postgres; tenant B refused tenant A's held ids.
- Structured warnings: kv and pg codecs, conformance suite.
- `/mine` routes: uniform 404 for other users and for the same user under other scopes or principal type; 403 without identity or with an invalid name; JSON key denylist; list and describe budget tests; goldens.
- Export: changesets listed without hashes, claims or user keys; a vanished changeset is skipped.
- Build and vet on default, sqlite and postgres; touched packages pass on all three backends (one flaky entitymanager test passed four reruns); lint 0; comment-lint, comment-body, arch-lint, plimsoll, archguard pass.
- Design review, code review and security review, each with a recheck; review responses on the ticket.

## Quality

- [x] Code follows project patterns (check similar code)
- [x] Checked for DRY opportunities — repeated literals, expressions, or
patterns extracted to a helper / constant / type where it sharpens the contract
(don't extract for its own sake; AGENTS.md "three similar lines is better than a
premature abstraction" still holds)
- [x] No security issues introduced
- [x] No silent failures (errors logged AND returned)
- [x] No debug code left behind
