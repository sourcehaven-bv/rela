---
id: IMPL-CO4O7HK
type: implementation-checklist
title: 'Implementation: Free the UI module tests from rela internals'
started: "2026-12-07"
completed: "2026-12-07"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Development

- [x] ~~Unit tests written for new code~~ (N/A: no production code; the change rewrites tests)
- [x] ~~Integration tests written~~ (N/A: rela's integration tests are unchanged)
- [x] Happy path implemented
- [x] Edge cases from planning handled
- [x] ~~Error handling in place~~ (N/A: test-only change)

## Test Quality

- [x] Using fixture builders or factories for test data
- [x] No hardcoded values in assertions when object is in scope
- [x] Only specifying values that matter for the test
- [x] Interpolated values constructed from objects, not hardcoded
- [x] Property comparisons use original object, not hardcoded strings

## Manual Verification

- [x] ~~Feature manually tested end-to-end~~ (N/A: no runtime behaviour changes)
- [x] Each acceptance criterion verified with test scenario from planning
- [x] Edge cases manually verified

**Verification Evidence:**
1. `go test ./internal/archguard` passes with the exemption list deleted; `grep rela/internal/ internal/dataentry cmd/rela-desktop` finds only the UI module's own packages.
2. `go test ./internal/dataentry/...` passes. Break checks: an unconfined `os.Open` in the `custom/` helper fails `TestOpenCustomEntry_SymlinkInsideProject` and `TestOpenCustomEntryFile_NeverEscapes`; removing the fake palette check fails `TestHandleAPIPaletteCRUD/PUT_rejects_invalid_palette`. The first run caught one difference: rela's `rootfs` stats by opening, so the helper does too (`TestCustomAssetExists_MatchesOpen/unreadable_file`).
3. No file under `pkg/` changed.

## Quality

- [x] Code follows project patterns (check similar code)
- [x] Checked for DRY opportunities
- [x] No security issues introduced
- [x] ~~No silent failures~~ (N/A: test-only change)
- [x] No debug code left behind
