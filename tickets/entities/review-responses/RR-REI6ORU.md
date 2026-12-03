---
id: RR-REI6ORU
type: review-response
title: Moved routes must keep no-store and live recording
finding: 'Design and security: mounting the routes on the outer mux would lose noCacheMiddleware and recordServed.'
severity: minor
resolution: 'Addressed: UI.MountAPI mounts on the inner /api/ mux. TestUIRoutes_FullBuildServesThemOnTheAPIMux checks the no-store header on all 12 routes in a full build.'
status: addressed
---
