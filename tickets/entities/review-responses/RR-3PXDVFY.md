---
id: RR-3PXDVFY
type: review-response
title: 'Design: notifier needs raw store access'
finding: desktopnotify reads store and state.KV; moving it out would need an ungated store.
severity: critical
resolution: Rule evaluation stays in rela behind LocalProject.Notices as the bound principal over the visibility reader; only OS delivery moves (DEC-QN21QLD).
status: addressed
---
