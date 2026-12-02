---
id: IMPL-FL1I5CW
type: implementation-checklist
title: 'Implementation: Publish @sourcehaven-bv/rela-client to npm from release.yml'
started: "2026-11-30"
completed: "2026-11-30"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Development

- [x] ~~Unit tests written for new code~~ (N/A: workflow YAML and docs; the shell checks were exercised locally, see evidence)
- [x] ~~Integration tests written (test full flow, not just units)~~ (N/A: a live OIDC publish cannot run outside a release; first stable tag verifies it)
- [x] Happy path implemented
- [x] Edge cases from planning handled
- [x] Error handling in place (errors surfaced, not swallowed)

## Test Quality

- [x] ~~Using fixture builders or factories for test data~~ (N/A: no test code)
- [x] ~~No hardcoded values in assertions when object is in scope~~ (N/A: no test code)
- [x] ~~Only specifying values that matter for the test~~ (N/A: no test code)
- [x] ~~Interpolated values constructed from objects, not hardcoded~~ (N/A: no test code)
- [x] ~~Property comparisons use original object, not hardcoded strings~~ (N/A: no test code)

## Manual Verification

- [x] Feature manually tested end-to-end
- [x] Each acceptance criterion verified with test scenario from planning
- [x] Edge cases manually verified

**Verification Evidence:**
- `actionlint`: no findings in the new jobs (one existing label warning for
`ubuntu-26.04`).
- Pack steps run locally: `npm ci --ignore-scripts`, version set to 26.12.0,
typecheck, 38 unit tests pass, build, `npm pack` gives a 17-file tarball
(`dist`, `bin`, README, package.json) with name, version and repository set.
- `npm publish <tarball> --provenance --dry-run` succeeds.
- Version regex: accepts `v26.12.0`; rejects `v26.12.0-alpha`, `v1.2.3;rm`,
`v0.15`.
- `sha256sum -c` fails on a wrong hash and passes on the right one.
- Registry check: an unpublished package gives E404 and proceeds; an existing
version prints exactly `"<version>"` and skips; a missing version of an existing
package gives E404 and proceeds.
- The live OIDC publish is verified on the first stable tag after setup.

## Quality

- [x] Code follows project patterns (check similar code)
- [x] Checked for DRY opportunities — repeated literals, expressions, or
patterns extracted to a helper / constant / type where it sharpens the contract
(don't extract for its own sake; AGENTS.md "three similar lines is better than a
premature abstraction" still holds)
- [x] No security issues introduced
- [x] No silent failures (errors logged AND returned)
- [x] No debug code left behind
