---
id: RR-7NMB3XA
type: review-response
title: Watch round holds a shared slot for its whole callback
finding: runWatchRound took one of four global slots for the whole round callback with no deadline; a UI that writes to a stalled client inside round would hold the slot, and four such clients would freeze every watch on the server. The automated security review flagged the same starvation.
severity: significant
resolution: 'The slot now bounds each loopback read: runWatchRound puts liveHub.watchRounds on the round context (watchSlotsKey) and uiLoopback.RoundTrip holds a slot per read, so the UI''s own work holds none. TestWatch_ConcurrentRoundReadsAreBounded pins it and a watch ending while its read waits.'
status: addressed
---
