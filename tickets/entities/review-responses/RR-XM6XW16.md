---
id: RR-XM6XW16
type: review-response
title: DropEntity conflates delete and purge
finding: A delete should keep ops for the reviewer as stale; a purge must remove copied content.
severity: significant
resolution: MarkStale after delete; PurgeEntity after history purge or erasure removes every op that targets or references the entity.
status: addressed
---
