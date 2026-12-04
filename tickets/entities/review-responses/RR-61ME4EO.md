---
id: RR-61ME4EO
type: review-response
title: API reference contradicts itself on sharing and freshness
finding: It said readers share a run and that any change starts a new run; the head trails a write.
severity: minor
resolution: 'Reworded: requests from one reader share a run; a change is reflected once seen, at the latest after one minute; plan and ticket match.'
status: addressed
---
