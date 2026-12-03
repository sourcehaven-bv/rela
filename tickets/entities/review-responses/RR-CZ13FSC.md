---
id: RR-CZ13FSC
type: review-response
title: Loopback serves writes from read contexts
finding: Host.API served writes for any edge-marked context, so a GET handler or a watch round could write as the user.
severity: minor
resolution: The edge mark records whether the edge request wrote; a write from a read mark answers 405 api_edge_read_only (TestRequireAPIEdge).
status: addressed
---
