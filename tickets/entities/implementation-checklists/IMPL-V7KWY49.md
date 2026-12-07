---
id: IMPL-V7KWY49
type: implementation-checklist
title: 'Implementation: Release DMG for darwin-amd64 fails: hdiutil runs out of space'
started: "2026-12-07"
completed: "2026-12-07"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Development

- [x] ~~Unit tests written for new code~~ (N/A: workflow-only change; verified by a scratch run on the macOS runner)
- [x] ~~Integration tests written (test full flow, not just units)~~ (N/A: workflow-only change; verified by a scratch run on the macOS runner)
- [x] Happy path implemented
- [x] Edge cases from planning handled
- [x] Error handling in place (errors surfaced, not swallowed)

## Test Quality

- [x] ~~Using fixture builders or factories for test data~~ (N/A: workflow-only change; verified by a scratch run on the macOS runner)
- [x] ~~No hardcoded values in assertions when object is in scope~~ (N/A: workflow-only change; verified by a scratch run on the macOS runner)
- [x] ~~Only specifying values that matter for the test~~ (N/A: workflow-only change; verified by a scratch run on the macOS runner)
- [x] ~~Interpolated values constructed from objects, not hardcoded~~ (N/A: workflow-only change; verified by a scratch run on the macOS runner)
- [x] ~~Property comparisons use original object, not hardcoded strings~~ (N/A: workflow-only change; verified by a scratch run on the macOS runner)

## Manual Verification

- [x] Feature manually tested end-to-end
- [x] Each acceptance criterion verified with test scenario from planning
- [x] Edge cases manually verified

**Verification Evidence:** Scratch workflow run 47916697419 on macos-latest
(macos-26-arm64) ran the release build, bundle and DMG steps for amd64 and
arm64. Unchanged command: amd64 fails with No space left on device, arm64
passes. With the explicit -size (same formula as release.yml): both pass and
`hdiutil verify` reports VALID (amd64 DMG 32.5 MB).

## Quality

- [x] Code follows project patterns (check similar code)
- [x] Checked for DRY opportunities — repeated literals, expressions, or
patterns extracted to a helper / constant / type where it sharpens the contract
(don't extract for its own sake; AGENTS.md "three similar lines is better than a
premature abstraction" still holds)
- [x] No security issues introduced
- [x] No silent failures (errors logged AND returned)
- [x] No debug code left behind
