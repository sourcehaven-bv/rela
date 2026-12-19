---
id: RR-U7TBSY3
type: review-response
title: The purge reason was missing from the audit record
finding: Erasing proposals when no version matched left no reason; flags were not checked on every backend.
severity: minor
resolution: Flags are checked first and the reason is in the audit summary. TestHistoryPurge_ChecksFlagsFirst.
status: addressed
---
