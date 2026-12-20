---
id: RR-XZ8BL3C
type: review-response
title: sqlite unknown function fails silently
finding: sqlitestore rollupAggregateSQL default returns NULL where pgstore fails loudly.
severity: minor
reason: Pre-existing for every function; the storetest conformance suite runs avg on sqlite in CI and catches a missing case. Not changed here.
status: wont-fix
---
