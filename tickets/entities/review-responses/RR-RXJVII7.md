---
id: RR-RXJVII7
type: review-response
title: Placed flag beside another destination still removed the pinned row
finding: PlacedBuiltins counted any entry with search/analysis set. An entry with list and search rendered as the list, and a group header with search rendered as a heading, but both removed the pinned Search row. Search vanished with no load error.
severity: significant
resolution: PlacedBuiltins counts only an entry whose single destination is the row (navEntryDestinations). Validation rejects search/analysis next to another destination or on a group. Tests cover both scenarios.
status: addressed
---
