---
id: RR-E2G19IF
type: review-response
title: Audit rules and relation_writes
finding: 'Restriction.Narrows and A12 must treat relation_writes correctly: it widens and must not count as a narrowing, and A12 must not report it.'
severity: minor
resolution: 'relation_writes stays out of Narrows (a baseline with only this key is still reported inert, which is true) and out of A12. A tier-B finding for an entry that opens nothing is deferred: such an entry is harmless.'
status: addressed
---
