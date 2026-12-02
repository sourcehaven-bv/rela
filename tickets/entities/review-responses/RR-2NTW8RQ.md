---
id: RR-2NTW8RQ
type: review-response
title: Redirect checks tab visibility only
finding: The redirect does not check a page-level gate.
severity: significant
reason: Pages have no page-level gate. sidebarPages serves every page with the tabs visiblePageTabs allows, and PageView renders any served tab, so a visible detail tab always opens a page that renders.
status: wont-fix
---
