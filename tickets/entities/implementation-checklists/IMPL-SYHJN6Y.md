---
id: IMPL-SYHJN6Y
type: implementation-checklist
title: 'Implementation: Correct the analyze exit codes in the testing guide'
started: "2026-12-15"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Development

- [x] ~~Unit tests written for new code~~ (N/A: docs only)
- [x] ~~Integration tests written (test full flow, not just units)~~ (N/A: docs only)
- [x] Happy path implemented
- [x] ~~Edge cases from planning handled~~ (N/A: docs only)
- [x] ~~Error handling in place (errors surfaced, not swallowed)~~ (N/A: docs only)

## Test Quality

- [x] ~~Using fixture builders or factories for test data~~ (N/A: no tests)
- [x] ~~No hardcoded values in assertions when object is in scope~~ (N/A: no tests)
- [x] ~~Only specifying values that matter for the test~~ (N/A: no tests)
- [x] ~~Interpolated values constructed from objects, not hardcoded~~ (N/A: no tests)
- [x] ~~Property comparisons use original object, not hardcoded strings~~ (N/A: no tests)

## Manual Verification

- [x] Feature manually tested end-to-end
- [x] Each acceptance criterion verified with test scenario from planning
- [x] ~~Edge cases manually verified~~ (N/A: docs only)

**Verification Evidence:** `rela` built from develop, run on scratch projects with one unparsable entity file or one unparsable relation file, with and without `-o json` (same codes). Entity file: cardinality 0, properties 2 with status `success`, validations 2 (0 when the schema has no rules), all 2 with status `error`. Relation file: cardinality, properties and validations 0, all 2. The old script exits 0 on a clean project with an unreadable entity file; the new script prints `properties: success, exit 2` and exits 1. The workflow step under `bash --noprofile --norc -eo pipefail` also fails there, and passes on the clean project. `just docs` regenerated `docs/testing.md` with only this change.
<!-- Document what you tested and the results -->

## Quality

- [x] Code follows project patterns (check similar code)
- [x] ~~Checked for DRY opportunities — repeated literals, expressions, or~~ (N/A: docs only)
patterns extracted to a helper / constant / type where it sharpens the contract
(don't extract for its own sake; AGENTS.md "three similar lines is better than a
premature abstraction" still holds)
- [x] No security issues introduced
- [x] No silent failures (errors logged AND returned)
- [x] No debug code left behind
