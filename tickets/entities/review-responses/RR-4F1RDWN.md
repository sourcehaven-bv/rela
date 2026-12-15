---
id: RR-4F1RDWN
type: review-response
title: The retry was too broad
finding: A conflict error also covers a taken id and an existing edge, so a lasting error would run every hook again.
severity: significant
resolution: 'Design: one retry from fresh state, only for a changed row or a newly appeared edge to clear.'
status: addressed
---
