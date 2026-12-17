---
id: RR-3Y1U80A
type: review-response
title: The source does not separate stdio from HTTP
finding: Both have the same source label, and only opening a changeset compares it.
severity: minor
resolution: They have their own labels, and every call compares it.
status: addressed
---
