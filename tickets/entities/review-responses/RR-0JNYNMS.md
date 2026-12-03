---
id: RR-0JNYNMS
type: review-response
title: Slow gantt replays can go silent or refetch every round
finding: A replay over the timeout keeps the old hash; an exhausted round falls back to refetch for every gantt subscription.
severity: significant
resolution: 'Added liveMaxGanttPerConn (2: 400 too_many_gantts) and liveMaxGanttPerIdentity (4: 429). Threat model corrected. TestLiveGantt_Caps.'
status: addressed
---
