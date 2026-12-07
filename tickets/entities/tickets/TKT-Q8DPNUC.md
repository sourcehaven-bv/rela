---
id: TKT-Q8DPNUC
type: ticket
title: S3 object storage for attachment bytes (postgres)
kind: enhancement
priority: medium
effort: l
started: "2026-12-04"
completed: "2026-12-04"
status: done
---

## Description

The PostgreSQL build keeps attachment bytes in the `attachments` table. Large
deployments want them in an S3-compatible bucket next to PostgreSQL, while a
database-only deployment keeps working.

This adds object storage for attachment bytes on the postgres build:

- `RELA_S3_*` environment variables turn it on (env only, never flags).
- Objects are content-addressed per schema: `<prefix>/<schema>/sha256/<hex>`.
- The row stays the source of truth; reads verify SHA-256 before serving.
- `rela db blobs status|migrate --to s3|db|gc` moves bytes both ways and
deletes unreferenced objects. A shared/exclusive advisory lock per object keeps
GC from deleting an object a writer is committing.
- Tenant erase deletes the tenant's objects before dropping the schema and
refuses when objects exist but no object storage is configured.
- Versioned buckets and buckets without default encryption are refused.
- Each server deletes unreferenced objects every `RELA_S3_GC_INTERVAL` (24h).

## Acceptance criteria

- New uploads go to S3 when configured; table rows stay readable.
- `migrate --to s3` and `--to db` are resumable and skip rows changed meanwhile.
- GC never deletes an object a committed row names (concurrent test).
- Tampered objects are never served.
- The S3 client links only into the postgres build.

## Out of scope

GC grace period, batched deletes, S3 for fs/sqlite.
