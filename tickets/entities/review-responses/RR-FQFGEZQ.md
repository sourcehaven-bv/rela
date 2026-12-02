---
id: RR-FQFGEZQ
type: review-response
title: Many tiny chunks exceed 0.2 s
finding: About 10,900 one-line blocks took 0.25 s from fixed per-conversion cost.
severity: significant
resolution: MaxSanitizeChunks=512 escapes later chunks; TestSanitizeMarkdown_ManyChunksAreBounded (10 ms).
status: addressed
---
