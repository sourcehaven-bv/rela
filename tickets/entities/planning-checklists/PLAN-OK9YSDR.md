---
id: PLAN-OK9YSDR
type: planning-checklist
title: 'Planning: Analyze cache per reader; documents as Markdown'
started: "2026-12-04"
completed: "2026-12-04"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Understanding

- [x] Problem/requirements clearly understood
- [x] Scope defined (what's in/out documented below)
- [x] Acceptance criteria documented with specific test scenarios

**Scope:**

In: `analyzeCache` (`internal/httpapi/analyze_cache.go`) and its use in the
analyze handler; `changefeed.Bus.Head`; `format=markdown` on anchored and
standalone document reads, `DocumentResponse.Markdown`, the paired Markdown
cache file; tests; the API reference.

Out: making the analysis itself cheaper; a cache shared across nodes; link
rewriting (`return_to`) in Markdown; sanitizing either document form.

**Acceptance Criteria:**
1. Repeat read served; another reader, a write, the TTL make a new run
(`TestAnalyzeCache_KeepsOneResultPerReaderAndState`), and every input of the
read gate changes the key (`TestAnalyzeCache_KeyCoversEveryReadGateInput`).
2. No cache without a bound request, a counting feed, for an uncomparable
policy (`TestAnalyzeCache_DoesNotCacheWithoutAGateOrAFeed`,
`TestAnalyzeCache_DoesNotCacheAnUncomparablePolicy`); `as_of` reads are never
keyed (`analyzeCache.key`).
3. Concurrent misses run once, a cancelled run is not kept, a full cache drops
the oldest (`TestAnalyzeCache_ConcurrentMissesShareOneRun`,
`TestAnalyzeCache_DoesNotKeepARunWhoseRequestEnded`,
`TestAnalyzeCache_FullCacheDropsTheOldest`, `TestAnalyzeCache_PanicLeavesNoRunInFlight`,
`TestAnalyzeCache_WaiterTakesOverFromACancelledRun`), an oversized result is not
kept and an entry is stamped at run start
(`TestAnalyzeCache_DoesNotKeepAnOversizedResult`,
`TestAnalyzeCache_EntryIsStampedAtRunStart`).
4. `format=markdown` on both kinds, other formats 400 before rendering
(`TestDocuments_FormatMarkdown`).
5. Cached Markdown pairs with its HTML (`TestDocuments_CachedMarkdownPairsWithItsHTML`),
and a command render serves its kept Markdown and renders again without one
(`TestAnchoredDocument_CachedMarkdown`); two documents over one entry keep their
own cached render (`TestHandleV1Documents_CacheIsPerDocument`).

## Research

- [x] ~~For larger features: run `/research` to create a structured research doc~~ (N/A: two small read additions)
- [x] ~~Searched for existing libraries that solve this problem~~ (N/A: an in-process cache map; `x/sync/singleflight` keys on strings, the key here holds a schema pointer and a policy value)
- [x] Checked codebase for similar patterns or reusable code
- [x] ~~Looked for reference implementations in other projects~~ (N/A)
- [x] Reviewed relevant rela concepts for prior art

**Research Doc:** N/A.

**Existing Solutions:**
- `changefeed.Bus` already counts entity and relation changes; `Head` exposes
the count as a cache key component.
- The document service already keeps a command render's HTML in `state.KV`
keyed by entry id and validates it by a content hash; the Markdown file sits
beside it.

## Approach

- [x] Technical approach chosen and documented
- [x] Approach builds on existing patterns (not reinventing)
- [x] Alternatives considered (document why rejected)
- [x] Dependencies identified (packages, APIs, types)

**Technical Approach:** see the ticket. The key holds everything the read gate
depends on, so no answer reaches another reader. A miss waits for an in-flight
run of the same key; if that run's request ended, the miss runs itself. The
Markdown file holds the HTML's SHA-256, a newline and the Markdown.

Alternatives rejected:
- Caching across readers and filtering per reader: the analysis is gated
during the run (issues on unreadable entities are never produced), so a shared
result would need re-gating per issue; per-reader keeps one rule.
- Invalidating on events instead of a key: the feed may drop events under a
burst; the TTL bounds staleness either way.

**Files to modify:** `internal/httpapi/analyze_cache.go`,
`internal/httpapi/analyze_handler.go`, `internal/changefeed/changefeed.go`,
`internal/httpapi/api_v1.go`, `internal/httpapi/document.go`,
`internal/httpapi/standalone_document_handler.go`,
`pkg/apiwire/v1/responses.go`, tests, archguard API snapshot,
`docs/data-entry/api-reference.md`.

## Security Considerations

- [x] Input sources identified (user input, config, external APIs)
- [x] Input validation approach defined (allowlist preferred over blocklist)
- [x] Security-sensitive operations identified (file access, auth, crypto)
- [x] Error handling doesn't leak sensitive information

**Input Sources & Validation:** `format` is an allowlist (`html`, `markdown`,
empty); anything else is 400 before a render. No other input.

**Security-Sensitive Operations:**

| Threat | Mitigation |
| --- | --- |
| A cached analysis reaches another reader. | The key holds the principal with its claims, the membership closure, the unmatched-verified flag, world and day; without a bound request under a Declarative policy nothing is cached. Pinned by AC 1 and 2. |
| A grant change is not seen. | A new ACL policy takes a new App (restart or tenant rebuild), which starts a new cache, and the policy value is in the key; a membership change changes the closure in the key; a config reload a new schema snapshot. |
| A stale result after a write. | An entry is stamped when its run started, so it shows no state older than the TTL. The feed head moves once the server has seen a write (a moment after it lands; on postgres after the NOTIFY round trip); the TTL (one minute) bounds the worst case, including a dropped event. A client that saves and at once reads `_analyze` can get the result from before the write; a refetch woken by the live stream cannot, because the head moves before the stream wakes. |
| Memory growth. | At most 64 entries; a result over 1 MiB as JSON is not kept, so the cache holds at most 64 MiB. Expired entries are dropped on the next lookup of their key or the next keep, else they stay in memory until restart (internal operational data, never exported). In-flight runs are one per key. |
| Thundering herd after a write. | Concurrent misses share one run (AC 3). |
| A cancelled request poisons the cache. | A run whose request ended is neither kept nor shared (AC 3). |
| A map lookup panics on an uncomparable policy. | Such a policy is not cached (AC 2). |
| Several instances. | Each node keeps its own cache; a write on another node is seen through that node's feed (postgres NOTIFY feeds the change feed) or within the TTL. |
| Markdown injects script in a client. | Neither the HTML (rendered with goldmark `WithUnsafe`) nor the Markdown is sanitized on the server; the field docs and the API reference say a client sanitizes what it renders, as the SPA does for HTML. |
| The command-render cache is shared across principals. | Unchanged from before: a command render reads the whole entry under elevation and its HTML is cached per entry for every reader with the document's `permission:`. The Markdown is the same content before conversion, so sharing it discloses nothing the HTML does not. The cache file was keyed by entry and content only, so two `command:` documents over one entry could answer with each other's render; it is now keyed by the document too (`TestHandleV1Documents_CacheIsPerDocument`). |
| Cache files are never removed. | Pre-existing for the HTML; the `.md` file follows it. Tracked as BUG-AL635H2. Both are internal operational data, not part of the export. |
| Two renders pair mismatched HTML and Markdown. | The Markdown carries the HTML's hash and is dropped on mismatch (AC 5). |

## Test Plan

- [x] Test scenarios documented for each acceptance criterion
- [x] Edge cases identified and documented
- [x] Negative test cases defined (invalid input, error conditions)
- [x] Integration test approach defined (not just unit tests)

**Test Scenarios:** each criterion names its test. The cache tests run with a
real Declarative policy and a started change feed; the document tests go through
the documents handler.

**Edge Cases:** closed feed, unbound request, uncomparable policy, cancelled
run, full cache, Markdown with newlines, a cache file without a hash.

**Negative Tests:** `format=pdf` is 400 and renders nothing.

## Risk Assessment

- [x] Technical risks assessed with mitigations
- [x] Security risks assessed (see Security Considerations)
- [x] Effort estimated (xs/s/m/l/xl)

**Risks:** cross-reader leakage through a key that misses an input of the read
gate; mitigated by keying on every input and refusing to cache without a bound
request. Effort: m.

## Documentation Planning

- [x] User-facing docs identified (skip if internal refactor)
- [x] Docs-checklist will be created when entering implementation

**Documentation Impact:**
- [x] `docs/data-entry/api-reference.md`: `_analyze` caching, documents as
Markdown.

## Design Review

- [x] Run `/design-review` before starting implementation
- [x] All critical/significant findings addressed in plan

**Design Review Findings:** RR-HM6KON3, RR-26XG4LI, RR-L5E1PFM, RR-TDAY1R1,
RR-7QZ3PG5, RR-Z128EI3, RR-ZPNDU9W, RR-538OQ1S (all addressed)

Disclosure: the code was written during the Halyard port before this ticket; the
design review ran on that code and this plan addresses it.
