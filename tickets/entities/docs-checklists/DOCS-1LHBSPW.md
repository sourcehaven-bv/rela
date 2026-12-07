---
id: DOCS-1LHBSPW
type: docs-checklist
title: 'Docs: Harden S3 attachment GC and uploads'
status: done
---

<!-- @managed: agent-workflow v1 -->

## Code Documentation

- [x] Comments where logic isn't obvious: the collector timeouts and residual risk in the protocol comment (blob.go), CollectGarbage and collectBatch (why candidates first and why separate statements), Put/put (why the hash is signed on HTTP too)
- [x] Function/type docs if public API: BlobGCOptions, BlobGCResult.Busy, DeleteMany, List before, s3cfg.GCMinAge and DefaultGCMinAge

## Project Documentation

- [x] ~~README updated (if applicable)~~ (N/A: storage details live in the PostgreSQL guide)
- [x] ~~AGENTS.md updated (if new patterns)~~ (N/A: no new pattern)
- [x] Help text accurate (if CLI changes): `rela db blobs gc --min-age` help names RELA_S3_GC_MIN_AGE and the 1h default

## External Documentation

- [x] ~~Changelog entry added~~ (N/A: the repo keeps no changelog; release notes come from commits)
- [x] API docs updated (if applicable): docs/postgres-backend.md (via GUIDE-postgres-backend): RELA_S3_GC_MIN_AGE, upload checksums, batched gc, busy objects, --min-age
