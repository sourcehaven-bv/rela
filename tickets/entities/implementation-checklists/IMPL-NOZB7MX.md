---
id: IMPL-NOZB7MX
type: implementation-checklist
title: 'Implementation: Update stale gitleaks ignore entries after the history rewrite'
started: "2026-12-14"
completed: "2026-12-14"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Development

- [x] ~~Unit tests written for new code~~ (N/A: no code changed)
- [x] ~~Integration tests written (test full flow, not just units)~~ (N/A: no code changed)
- [x] Happy path implemented
- [x] Edge cases from planning handled
- [x] ~~Error handling in place (errors surfaced, not swallowed)~~ (N/A: no code changed)

## Test Quality

- [x] ~~Using fixture builders or factories for test data~~ (N/A: no tests changed)
- [x] ~~No hardcoded values in assertions when object is in scope~~ (N/A: no tests changed)
- [x] ~~Only specifying values that matter for the test~~ (N/A: no tests changed)
- [x] ~~Interpolated values constructed from objects, not hardcoded~~ (N/A: no tests changed)
- [x] ~~Property comparisons use original object, not hardcoded strings~~ (N/A: no tests changed)

## Manual Verification

- [x] Feature manually tested end-to-end
- [x] Each acceptance criterion verified with test scenario from planning
- [x] Edge cases manually verified

**Verification Evidence:**
- gitleaks 8.30.1 (checksum verified) on a fresh clone: 10 findings before, 0 after.
- None of the seven recorded commit hashes exists in the repository.
- The hex value in the webhook test is the SHA-256 of `web01.example.com/http`.
- The nonce in the collab test decodes to the sample text of RFC 6455.
- Both vendored mermaid versions have the same SHA-256 as the files in the npm releases 12.3.0 and 12.4.1.
- The other matches are a made-up hash, an attachment path, a systemd-creds name and prose.

## Quality

- [x] Code follows project patterns (check similar code)
- [x] ~~Checked for DRY opportunities — repeated literals, expressions, or patterns extracted to a helper / constant / type where it sharpens the contract (don't extract for its own sake; AGENTS.md "three similar lines is better than a premature abstraction" still holds)~~ (N/A: no code changed)
- [x] No security issues introduced
- [x] ~~No silent failures (errors logged AND returned)~~ (N/A: no code changed)
- [x] No debug code left behind
