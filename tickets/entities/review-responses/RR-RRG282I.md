---
id: RR-RRG282I
type: review-response
title: Wakes outside the graph trigger full rounds
finding: Records, comments, piles and git wakes replayed every subscription, fired on refused writes and did not cross nodes.
severity: significant
resolution: 'Removed from this change: no wake source outside the graph is added here, and records, comments, piles and git paths are refused. Their wakes are redesigned in a separate ticket (topic rounds, success only, across nodes).'
status: addressed
---
