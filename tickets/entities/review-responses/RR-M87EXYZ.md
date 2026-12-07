---
id: RR-M87EXYZ
type: review-response
title: rela-deck copied rela-server's UI wiring
finding: Two copies of the UI options could drift and switched deployments would silently lose a feature.
severity: significant
resolution: New internal/dataentry/serverui.Options is the one list; both mains call it.
status: addressed
---
