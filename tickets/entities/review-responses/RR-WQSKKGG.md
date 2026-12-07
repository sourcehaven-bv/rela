---
id: RR-WQSKKGG
type: review-response
title: TTL counted from run end
finding: Entries were stamped when the run finished, so staleness could exceed the TTL by the run time.
severity: minor
resolution: Stamped at run start; TestAnalyzeCache_EntryIsStampedAtRunStart.
status: addressed
---
