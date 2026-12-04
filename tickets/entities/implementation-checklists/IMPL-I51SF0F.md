---
id: IMPL-I51SF0F
type: implementation-checklist
title: 'Implementation: Analyze cache per reader; documents as Markdown'
started: "2026-12-04"
completed: "2026-12-04"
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

- [x] Feature manually tested end-to-end
- [x] Each acceptance criterion verified with test scenario from planning
- [x] ~~Edge cases manually verified~~ (N/A: server-side edge cases; covered by tests)

**Verification Evidence:**
- AC 1: `TestAnalyzeCache_KeepsOneResultPerReaderAndState` (repeat read cached; bob never gets alice's run; a write and the TTL make a new run), `TestAnalyzeCache_KeyCoversEveryReadGateInput`.
- AC 2: `TestAnalyzeCache_DoesNotCacheWithoutAGateOrAFeed`, `TestAnalyzeCache_DoesNotCacheAnUncomparablePolicy` (panics without the Comparable check).
- AC 3: `TestAnalyzeCache_ConcurrentMissesShareOneRun` (8 readers, one run, under -race), `TestAnalyzeCache_DoesNotKeepARunWhoseRequestEnded`, `TestAnalyzeCache_FullCacheDropsTheOldest`, `TestAnalyzeCache_PanicLeavesNoRunInFlight`, `TestAnalyzeCache_WaiterTakesOverFromACancelledRun`.
- AC 4: `TestDocuments_FormatMarkdown` (both kinds; `format=pdf` is 400 and renders nothing).
- AC 5: `TestDocuments_CachedMarkdownPairsWithItsHTML`, `TestAnchoredDocument_CachedMarkdown` (command render).
- End to end: during the Halyard port a warm dashboard with the validation tile loaded in about 70 ms instead of about 5 s on the tickets project; the terminal client showed documents from `format=markdown`.
- `go test ./internal/httpapi/... ./internal/changefeed ./pkg/... ./internal/archguard`, `-race` on the cache tests, golangci-lint, arch-lint, comment gates.

## Quality

- [x] Code follows project patterns (check similar code)
- [x] Checked for DRY opportunities — repeated literals, expressions, or
patterns extracted to a helper / constant / type where it sharpens the contract
(don't extract for its own sake; AGENTS.md "three similar lines is better than a
premature abstraction" still holds)
- [x] No security issues introduced
- [x] No silent failures (errors logged AND returned)
- [x] No debug code left behind
