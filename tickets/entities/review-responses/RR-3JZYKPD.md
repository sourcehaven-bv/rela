---
id: RR-3JZYKPD
type: review-response
title: 'pkg/relaapp must not import the UI module'
finding: 'relaapp imported internal/dataentry/uiconfig for quick entry.'
severity: critical
resolution: 'relaapp drops the uiconfig import; the desktop reads the key itself; transitive go list -deps check per tag set.'
status: addressed
---
