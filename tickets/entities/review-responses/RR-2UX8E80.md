---
id: RR-2UX8E80
type: review-response
title: No-op hook cut CAS retries to 2
finding: A conflict was wrapped as hookedConflict whenever the hook ran, even when it changed nothing, so hooked types gave up after one rerun under normal contention.
severity: significant
resolution: Wrap only when the hook changed a value. Test case 'no-op hook' in TestSaveHook_ConflictRerunsOnce keeps the full budget.
status: addressed
---
