---
id: RR-84Q1JS3
type: review-response
title: A lost face move erased proposals on content that still exists
finding: A batch committed, then the process stopped or the follow failed; the sweep erased the moved proposals.
severity: critical
resolution: Moves are journaled in state.KV before the transaction, replayed at the next run, adopt-face and before each sweep tick, and cleared after they followed. Failures are returned. TestJournal_FollowsALostMove.
status: addressed
---
