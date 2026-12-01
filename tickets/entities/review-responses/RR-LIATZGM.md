---
id: RR-LIATZGM
type: review-response
title: Per-value sanitising misses values in template link position
finding: 'A value placed inside the template''s link syntax, as in [x]({{body.url}}), is not a link on its own, so a per-value check passes javascript: through.'
severity: significant
resolution: Sanitise the whole interpolated body for webhook sources (Source.SanitizeBody). The operator's own images and HTML in a webhook template are removed too; documented.
status: addressed
---
