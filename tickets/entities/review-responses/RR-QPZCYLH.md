---
id: RR-QPZCYLH
type: review-response
title: takeChanged drops keys silently
finding: A delta key marked with no rows owed was cleared with no frame.
severity: minor
resolution: It now sends live:changed and owes a reset; test added.
status: addressed
---
