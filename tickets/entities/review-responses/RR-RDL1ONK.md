---
id: RR-RDL1ONK
type: review-response
title: Old binary leaves a stale object_gen
finding: An older binary that changes a row's hash keeps object_gen, so the row names a key that does not exist and the collector deletes the legacy object.
severity: critical
resolution: Migration 0055 adds a trigger that clears object_gen when object_sha256 changes and object_gen does not. TestOlderBinaryWritesClearObjectGen runs the old upserts.
status: addressed
---
