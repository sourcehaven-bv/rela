---
id: RR-ZOUAWBJ
type: review-response
title: UI.Mount must register nothing under /api/
finding: 'Design: a UI that registers API paths on the outer mux bypasses the API middleware.'
severity: minor
resolution: 'Addressed: TestUI_MountAPIRoutes checks MountAPI serves all routes and Mount registers nothing under /api/.'
status: addressed
---
