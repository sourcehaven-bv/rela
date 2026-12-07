---
id: RR-FWYL63T
type: review-response
title: Panic in compute leaves its in-flight entry
finding: delete(c.inFlight, key) ran only after compute returned; a panic left the entry, turning caching off for that key and leaking it.
severity: significant
resolution: Cleanup and keep run in one deferred function before close(done); TestAnalyzeCache_PanicLeavesNoRunInFlight.
status: addressed
---
