---
id: RR-9N58SJL
type: review-response
title: Failed schema lookup cached for the process lifetime
finding: 'Code review: sync.Once cached a failed current_schema() lookup, breaking every later S3 read/write until restart.'
severity: significant
resolution: schemaFor caches only a successful lookup and retries on failure.
status: addressed
---
