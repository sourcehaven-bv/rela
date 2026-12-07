---
id: TKT-VCE30IJ
type: ticket
title: Harden S3 attachment GC and uploads
kind: enhancement
priority: medium
effort: m
started: "2026-12-07"
completed: "2026-12-07"
status: done
---

## Description

Items deferred from TKT-Q8DPNUC:

- A `--min-age` grace period for `rela db blobs gc` and the scheduled sweep, so recently uploaded objects are never collected.
- Batched deletes (S3 multi-object delete) in garbage collection and tenant erase.
- A SHA-256 upload checksum (`x-amz-checksum-sha256`) instead of Content-MD5.
