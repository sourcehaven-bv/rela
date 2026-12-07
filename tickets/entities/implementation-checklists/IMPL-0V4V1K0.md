---
id: IMPL-0V4V1K0
type: implementation-checklist
title: 'Implementation: Vendor mermaid 12.3.0 for the site'
started: "2026-12-07"
completed: "2026-12-07"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Development

- [x] ~~Unit tests written for new code~~ (N/A: xs vendored-asset refresh; verified by site/check-vendored.sh)
- [x] ~~Integration tests written (test full flow, not just units)~~ (N/A: xs vendored-asset refresh; verified by site/check-vendored.sh)
- [x] ~~Happy path implemented~~ (N/A: xs vendored-asset refresh; verified by site/check-vendored.sh)
- [x] ~~Edge cases from planning handled~~ (N/A: xs vendored-asset refresh; verified by site/check-vendored.sh)
- [x] ~~Error handling in place (errors surfaced, not swallowed)~~ (N/A: xs vendored-asset refresh; verified by site/check-vendored.sh)

## Test Quality

- [x] ~~Using fixture builders or factories for test data~~ (N/A: xs vendored-asset refresh; verified by site/check-vendored.sh)
- [x] ~~No hardcoded values in assertions when object is in scope~~ (N/A: xs vendored-asset refresh; verified by site/check-vendored.sh)
- [x] ~~Only specifying values that matter for the test~~ (N/A: xs vendored-asset refresh; verified by site/check-vendored.sh)
- [x] ~~Interpolated values constructed from objects, not hardcoded~~ (N/A: xs vendored-asset refresh; verified by site/check-vendored.sh)
- [x] ~~Property comparisons use original object, not hardcoded strings~~ (N/A: xs vendored-asset refresh; verified by site/check-vendored.sh)

## Manual Verification

- [x] ~~Feature manually tested end-to-end~~ (N/A: xs vendored-asset refresh; verified by site/check-vendored.sh)
- [x] ~~Each acceptance criterion verified with test scenario from planning~~ (N/A: xs vendored-asset refresh; verified by site/check-vendored.sh)
- [x] ~~Edge cases manually verified~~ (N/A: xs vendored-asset refresh; verified by site/check-vendored.sh)

**Verification Evidence:**
<!-- Document what you tested and the results -->

## Quality

- [x] ~~Code follows project patterns (check similar code)~~ (N/A: xs vendored-asset refresh; verified by site/check-vendored.sh)
- [x] ~~Checked for DRY opportunities — repeated literals, expressions, or~~ (N/A: xs vendored-asset refresh; verified by site/check-vendored.sh)
patterns extracted to a helper / constant / type where it sharpens the contract
(don't extract for its own sake; AGENTS.md "three similar lines is better than a
premature abstraction" still holds)
- [x] ~~No security issues introduced~~ (N/A: xs vendored-asset refresh; verified by site/check-vendored.sh)
- [x] ~~No silent failures (errors logged AND returned)~~ (N/A: xs vendored-asset refresh; verified by site/check-vendored.sh)
- [x] ~~No debug code left behind~~ (N/A: xs vendored-asset refresh; verified by site/check-vendored.sh)
