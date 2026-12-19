---
id: RR-2FKM2GQ
type: review-response
title: An append and a hook can deadlock
finding: An append locked expired changesets before its target; hooks lock in id order. PurgeProposer deleted in no fixed order.
severity: critical
resolution: The append locks its target first and prunes with SKIP LOCKED; PurgeProposer locks its rows in id order first. TestLocks_AppendAndHookDoNotDeadlock.
status: addressed
---
