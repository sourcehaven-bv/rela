---
id: RR-DVV7U88
type: review-response
title: Empty grouped result omits meta.groups
finding: A grouped read with no rows has no groups key like a flat list.
severity: minor
reason: The client knows it asked for group_by; an empty data array is unambiguous.
status: deferred
---
