---
id: RR-Z28D5AO
type: review-response
title: Path-keyed world and as-of logic would break if list-pipeline routes moved
finding: 'Design: world.go and asof.go judge _page_status and _dashboard/card by path. Moving their handlers to dataentry would split that logic across packages or silently drop world/as-of support.'
severity: critical
resolution: 'Addressed: the seven list-pipeline routes keep their code in httpapi and reach the UI as UIHost.Routes. world.go and asof.go use shared route-name constants in uihost.go.'
status: addressed
---
