---
id: RES-D8UM5VF
type: research
title: How should an Apple client replicate personal rela records through iCloud?
summary: Use CKSyncEngine for private records and keep field merging in rela.
status: done
---

## Problem

Synchronize personal records between Apple devices without a running server.

## Context

A live SQLite file has local locking and journal state. Existing remote sync
maps separate projects and may change identities.

## Options

- iCloud Drive has low integration cost but concurrent document edits require whole-file resolution.
- CloudKit web services work over HTTP but need authentication and scheduling code.
- Native CKSyncEngine handles transport and retries. It requires a Swift bridge and durable provider state. See https://developer.apple.com/videos/play/wwdc2023/10188/.

## Recommendation

Use native CloudKit with private records and a local database on each device.
Keep three-way field merge in Go using syncmerge. Persist the acknowledged
record alongside provider metadata. Hold divergent edits for explicit
resolution. Start with a fixed schema and archive instead of hard deletion.
