---
id: IMPL-049OAEK
type: implementation-checklist
title: 'Implementation: Marketing site and docs restructure'
started: "2026-11-29"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Development

- [x] ~~Unit tests written for new code~~ (N/A: docs, theme and a reference script; the one Go change is wiring covered by the tutorial build, deferred test in RR-XTUN31N)
- [x] ~~Integration tests written (test full flow, not just units)~~ (N/A: the tutorial builds run the full rela-docs flow end to end)
- [x] Happy path implemented
- [x] Edge cases from planning handled
- [x] Error handling in place (errors surfaced, not swallowed)

## Test Quality

- [x] ~~Using fixture builders or factories for test data~~ (N/A: no new Go tests)
- [x] ~~No hardcoded values in assertions when object is in scope~~ (N/A: no new Go tests)
- [x] ~~Only specifying values that matter for the test~~ (N/A: no new Go tests)
- [x] ~~Interpolated values constructed from objects, not hardcoded~~ (N/A: no new Go tests)
- [x] ~~Property comparisons use original object, not hardcoded strings~~ (N/A: no new Go tests)

## Manual Verification

- [x] Feature manually tested end-to-end
- [x] Each acceptance criterion verified with test scenario from planning
- [x] Edge cases manually verified

**Verification Evidence:**
1. `mkdocs build --strict` passes after fixing nine dead links it found.
2. `just docs-tutorials` builds both manuals with screenshots.
3. A mermaid page renders two diagrams with no non-origin requests.
4. rela-server in JWT mode: direct call 401; through the proxy the token is
   accepted (the next gate is the Origin check); a spoofed lowercase
   `x-auth-assertion` is dropped. No upstream gives 502; a non-loopback
   `--listen` is refused.
5. Every bash block in both tutorials ran in a scratch project.

## Quality

- [x] Code follows project patterns (check similar code)
- [x] Checked for DRY opportunities — repeated literals, expressions, or
patterns extracted to a helper / constant / type where it sharpens the contract
(don't extract for its own sake; AGENTS.md "three similar lines is better than a
premature abstraction" still holds)
- [x] No security issues introduced
- [x] No silent failures (errors logged AND returned)
- [x] No debug code left behind
