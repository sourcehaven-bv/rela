---
id: RR-ZODO4O2
type: review-response
title: Identity binding and view-id params on the new route
finding: The route must sit behind the router middleware and take its condition from the path id.
severity: nit
resolution: 'Registered behind the identity middleware; list_id/kanban_id query params are refused. Test: no-identity request fails closed.'
status: addressed
---
