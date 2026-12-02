---
id: RR-GH5009F
type: review-response
title: 'Design: pointer-keyed cache'
finding: A cache keyed by *Config grows or goes stale across reloads.
severity: significant
resolution: Dropped the cache. uiconfig decodes the small captured sections on use.
status: addressed
---
