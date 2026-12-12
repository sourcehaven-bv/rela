---
id: RR-LCJHRE8
type: review-response
title: Copy target error stacked two read-gate prefixes
finding: 'copy.go wrapped askFaceGate''s error as read gate on target: read gate: ...; the per-row errors also no longer name the row.'
severity: minor
resolution: 'The copy message now reads target: read gate: .... The row is deliberately not named: the security review counts that as an improvement for hidden rows.'
status: addressed
---
