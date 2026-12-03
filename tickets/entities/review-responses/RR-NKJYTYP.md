---
id: RR-NKJYTYP
type: review-response
title: 'Code: decode per request'
finding: uiconfig.Of decodes the small sections on every _config request.
severity: minor
reason: Two small YAML nodes per request; a cache keyed by snapshot was rejected in design review as stale-prone.
status: wont-fix
---
