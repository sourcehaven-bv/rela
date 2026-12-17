---
id: RR-GI9DFFQ
type: review-response
title: 'Security review: a second connection is used while the write lock is held'
finding: Conditions of automations on a created row were read outside the transaction, on a second connection, while the transaction held the write lock. With a small pool the applies could wait for each other.
severity: minor
resolution: Those conditions read the transaction's view. Triggers on stored rows still read outside it, as on an ordinary relation write. TestApply_ConcurrentSmallPool runs six applies with both kinds on a pool of two connections.
status: addressed
---
