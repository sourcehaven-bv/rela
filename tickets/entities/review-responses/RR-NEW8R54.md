---
id: RR-NEW8R54
type: review-response
title: Batch holds locks on live objects through the S3 call
finding: The collector try-locked every listed hash and held the locks of referenced objects for the whole delete request, blocking writers of common files.
severity: significant
resolution: A batch first selects unreferenced candidates without locks, then try-locks only those and checks again under the lock. Busy now counts only unreferenced objects.
status: addressed
---
