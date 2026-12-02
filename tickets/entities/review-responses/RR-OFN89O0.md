---
id: RR-OFN89O0
type: review-response
title: No test that a headless router stops serving the moved routes
finding: 'Design: the one intended behaviour change (headless 404) had no test.'
severity: significant
resolution: 'Addressed: TestRouterWalk_HeadlessServesNoUIRoutes sends GET/PUT/POST/DELETE to all 12 routes on a router without a UI and expects the stdlib 404. It runs in the CI Headless job.'
status: addressed
---
