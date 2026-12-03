---
id: RR-HBH2Y2R
type: review-response
title: Slow gantt replays can go silent or refetch every round
finding: A replay over the timeout keeps the old hash; an exhausted round falls back to refetch for every gantt subscription.
severity: significant
resolution: 'Bounded by the gantt caps: at most 4 gantt pairs per identity. So the fallback refetch is bounded too. The timeout behaviour is the existing one for every shape and is recorded as residual risk.'
status: addressed
---
