---
id: IMPL-Z72O44M
type: implementation-checklist
title: 'Implementation: Correct the BlobSweep godoc bound for object removal'
started: "2026-12-15"
status: done
completed: "2026-12-15"
---



## Development

- [x] ~~Unit tests written for new code~~ (N/A: comment-only change)
- [x] ~~Integration tests written (test full flow, not just units)~~ (N/A: comment-only change)
- [x] Happy path implemented
- [x] Edge cases from planning handled
- [x] ~~Error handling in place (errors surfaced, not swallowed)~~ (N/A: comment-only change)

## Test Quality

- [x] ~~Using fixture builders or factories for test data~~ (N/A: comment-only change)
- [x] ~~No hardcoded values in assertions when object is in scope~~ (N/A: comment-only change)
- [x] ~~Only specifying values that matter for the test~~ (N/A: comment-only change)
- [x] ~~Interpolated values constructed from objects, not hardcoded~~ (N/A: comment-only change)
- [x] ~~Property comparisons use original object, not hardcoded strings~~ (N/A: comment-only change)

## Manual Verification

- [x] Feature manually tested end-to-end
- [x] Each acceptance criterion verified with test scenario from planning
- [x] Edge cases manually verified

**Verification Evidence:** `just comment-lint` and golangci-lint on `internal/store/pgstore` pass. The bound follows `CollectGarbage` (objects younger than MinAge are not listed) and the sweep ticker (first run after one interval).


## Quality

- [x] Code follows project patterns (check similar code)
- [x] ~~Checked for DRY opportunities~~ (N/A: comment-only change)
- [x] No security issues introduced
- [x] ~~No silent failures (errors logged AND returned)~~ (N/A: comment-only change)
- [x] No debug code left behind
