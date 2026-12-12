---
id: RR-90ZEV3D
type: review-response
title: Ungated searcher in rule deps
finding: cascadeReadDeps carries the raw searcher, so a rule could turn search hits on hidden values into a message.
severity: significant
resolution: 'The rules run in the request-path gated validator: gated reader, traversal gate and gated relation graph. Lua rela.search in that validator still uses the raw searcher, the known TKT-GGQ0JT residual shared by every request-path rule; documented in the ticket.'
status: addressed
---
