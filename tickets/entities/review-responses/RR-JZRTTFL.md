---
id: RR-JZRTTFL
type: review-response
title: 'Design review: config validation and defaults unclear'
finding: sync_hash undeclared, range contradicts 0, show_values default.
severity: minor
resolution: hide_properties accepts undeclared names (rejects empty and managed); 0 or empty is off, else 1s..24h; show_values defaults true with one small query.
status: addressed
---
