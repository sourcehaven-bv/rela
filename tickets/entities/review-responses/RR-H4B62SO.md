---
id: RR-H4B62SO
type: review-response
title: Configure allowlist misses entities.*.notice
finding: 'TestAllowlist_ClassifiesEveryKey fails: every schema key must be editable or locked.'
severity: critical
resolution: Added entities.*.notice to the editable keys next to description; a Configure save still runs validateNotice at load.
status: addressed
---
