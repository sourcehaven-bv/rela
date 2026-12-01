---
id: RR-YG57DSI
type: review-response
title: 'Seam polish: panic in option, exported ProjectAssets and AppEntryContentType'
finding: option() panics if New fails; ProjectAssets and AppEntryContentType are exported for dataentry.
severity: minor
reason: New fails only on nil Files/Config, which NewApp already rejects. The exports are the smallest seam for phase 2; phase 3 revisits the boundary.
status: deferred
---
