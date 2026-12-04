---
id: RR-C945DPC
type: review-response
title: Ending while waiting for a slot is untested
finding: No deterministic test for a watch whose context ends while waiting for a slot.
severity: minor
resolution: TestWatch_ConcurrentRoundReadsAreBounded ends the watch while its read waits and checks the read fails and Watch returns nil.
status: addressed
---
