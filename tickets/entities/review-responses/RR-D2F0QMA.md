---
id: RR-D2F0QMA
type: review-response
title: 'Design: resolve TOCTOU and raw version on the wire'
finding: Rehashing at resolve lets an unseen change be overwritten; sending store.VersionOf to the client lets a reviewer test guesses of hidden values.
severity: critical
resolution: Check returns the caller-view validator (as servedETag). Resolve compares it with its own read and stores the raw version; Apply compares the raw version in its transaction.
status: addressed
---
