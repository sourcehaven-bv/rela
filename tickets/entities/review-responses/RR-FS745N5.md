---
id: RR-FS745N5
type: review-response
title: Refusing external refs breaks every scheduled write
finding: The script engine always sets the permission flag for external references.
severity: critical
resolution: The flag is ignored. Plan refuses a real change of an external reference.
status: addressed
---
