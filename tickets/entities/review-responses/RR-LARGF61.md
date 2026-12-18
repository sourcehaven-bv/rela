---
id: RR-LARGF61
type: review-response
title: 'Design review: time correlation of audit records and versions is unsound'
finding: Audit Time is taken inside the transaction while updated_at is its start; matching by time can show another user's value or always withhold.
severity: critical
resolution: Dropped version-derived values. Values are captured at write time into audit_values in the same transaction (exact per record).
status: addressed
---
