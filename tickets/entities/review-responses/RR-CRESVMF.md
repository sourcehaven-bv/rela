---
id: RR-CRESVMF
type: review-response
title: Refresh stale generation keys and include burst tests in race CI
finding: Queued callers would repeat stale work after invalidation and test names missed race selection
severity: significant
resolution: Resnapshot stale waiters outside both locks. Test generation changes and use Concurrent test names.
status: addressed
---
