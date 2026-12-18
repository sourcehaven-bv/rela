---
id: RR-KKLAVR6
type: review-response
title: Conditions with related() do not see the selected edges
finding: Only has_relation and count_relations use the graph that the manager passes. related(...) reads the store outside the transaction.
severity: critical
resolution: 'Design: transitions that depend on relations are judged again after the edges are written. The graph and the binder then read the view of the transaction.'
status: addressed
---
