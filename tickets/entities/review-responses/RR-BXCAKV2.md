---
id: RR-BXCAKV2
type: review-response
title: cursor literal and GET parity
finding: group_by with cursor is refused live but ignored on GET.
severity: minor
reason: The GET behaviour belongs to TKT-DHT6IZS; the live refusal is needed because a cursor replay would not mean what the client asked.
status: deferred
---
