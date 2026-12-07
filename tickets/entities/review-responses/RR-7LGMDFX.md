---
id: RR-7LGMDFX
type: review-response
title: HTTP rows decoding is lenient
finding: 'Design review: HTTP decodes rows without DisallowUnknownFields; the new surfaces are strict.'
severity: significant
reason: 'The HTTP PATCH handler is out of scope for this ticket because sibling sessions own the form and sync paths. Follow-up: make the HTTP rows field decode through entity.DecodeRowOpsJSON so all surfaces refuse unknown op fields.'
status: deferred
---
