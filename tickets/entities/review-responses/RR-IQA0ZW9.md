---
id: RR-IQA0ZW9
type: review-response
title: Restoring a deleted entity over HTTP is refused
finding: The restore of a deleted entity sends every snapshot property through the field write check, which refuses a sequence number as read-only. The restore then answers 403.
severity: minor
resolution: The check skips values that rela sets itself. The number comes from the stored snapshot and is kept. Pinned by TestHistoryRestore_DeletedEntityKeepsItsSequenceNumber.
status: addressed
---
