---
id: RR-CII7LMK
type: review-response
title: Bound test leaks goroutines on failure
finding: TestWatch_ConcurrentRoundsAreBounded left rounds blocked on release when it failed.
severity: minor
resolution: Replaced by TestWatch_ConcurrentRoundReadsAreBounded, which holds no blocked goroutines and drains the slots in t.Cleanup.
status: addressed
---
