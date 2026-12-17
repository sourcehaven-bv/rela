---
id: REV-V7EW99M
type: review-checklist
title: 'Review: Move a readable item within one personal pile'
started: "2026-12-17"
completed: "2026-12-17"
status: done
---

## Review

- [x] Reviewed the handler against pile reads and item removal. Unknown and inaccessible addresses share a response. The transaction verifies ownership and both items again.
- [x] Reviewed sequence assignment, concurrent removal and ordered trimming. PostgreSQL reuses sequence numbers in one owner transaction. KV moves whole records. No schema migration.
- [x] Ran both store suites, HTTP pile and routing tests, API snapshot and wire tests. Checked owner isolation, declared piles, promotion at capacity, missing addresses and multiple faces.
- [x] Verified the public docs and generated guide. No CLI behavior change. Full repository test, coverage and lint gates run in CI.
