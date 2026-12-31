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

## Extending the prototype to document apps

Copying SQLite files would include local state and bypass row validation.
Creating records through an ordinary form assigns new IDs and breaks links. Use
an owner-only document snapshot for typed properties, bodies and directed
relations. Restore new rows at their existing IDs through the entity manager.
For updates and deletions require the local version observed before merging.
Reject previews, hidden data and incompatible graph shapes. Apply endpoints
before edges and remove links before endpoints. Attachments and other side
stores need their own transport. Test races against edits and stale deletes.
