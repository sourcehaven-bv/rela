---
id: RR-48D0L5K
type: review-response
title: 'Design: headless StaticShell needs httpapi helpers'
finding: StaticShell's headless branch calls headlessRoot and withSpecLink, which stay in httpapi.
severity: significant
resolution: Exported httpapi.HeadlessRoot (headless root with the spec Link header). Headless const stays in httpapi.
status: addressed
---
