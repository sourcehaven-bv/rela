---
id: RR-09F96BO
type: review-response
title: Waiters fall back to uncached runs
finding: When the leader's request ended every waiter ran an uncached analysis; a waiter with a dead context also computed.
severity: minor
resolution: A waiter loops so one becomes the next run; a waiter whose own request ended returns at once; TestAnalyzeCache_WaiterTakesOverFromACancelledRun.
status: addressed
---
