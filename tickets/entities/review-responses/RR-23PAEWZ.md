---
id: RR-23PAEWZ
type: review-response
title: Reuse of legacy keys races with old writers
finding: New writers could reuse a legacy key that an old binary rewrites outside the lock.
severity: significant
resolution: Writers no longer reuse any key.
status: addressed
---
