---
id: RR-F03LWYY
type: review-response
title: Subtest setup calls the parent t
finding: The setup closures in TestWatch_AnonymousRefusedWhereEventsRefuses captured the parent t inside t.Run.
severity: minor
resolution: Setups take the subtest's t.
status: addressed
---
