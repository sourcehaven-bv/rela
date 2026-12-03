---
id: RR-SRTIGWX
type: review-response
title: Anonymous callers have no gantt identity cap
finding: The identity check skips principal.Unknown so anonymous clients could hold unbounded gantt subscriptions.
severity: significant
resolution: 'The gantt cap now applies to anonymous callers too: they share one identity and so 4 gantts together. TestLiveGantt_AnonymousShareTheGanttCap and a doc caveat.'
status: addressed
---
