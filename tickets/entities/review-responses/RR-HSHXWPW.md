---
id: RR-HSHXWPW
type: review-response
title: No-cache guarantee depends on a missing file
finding: setup-node turns caching on when a root package.json has packageManager.
severity: nit
resolution: 'Set package-manager-cache: false on both setup-node steps.'
status: addressed
---
