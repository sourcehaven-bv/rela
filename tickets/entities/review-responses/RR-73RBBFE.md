---
id: RR-73RBBFE
type: review-response
title: DeleteMany reports success after a cancelled context
finding: On GCS minio-go deletes one at a time and stops silently on a cancelled context, so erase could count objects that were not deleted.
severity: minor
resolution: DeleteMany returns the context error after the requests.
status: addressed
---
