---
id: RR-TETN4UR
type: review-response
title: Row keys diverge for rows created in rela
finding: A pushed row comes back keyed by the other system id so it looks removed and re-added.
severity: significant
resolution: 'The guide requires both systems to use the same key: store the rela key remotely or keep an id map.'
status: addressed
---
