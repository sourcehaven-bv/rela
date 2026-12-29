---
id: RR-DRR45G8
type: review-response
title: Assert typed query values and immediate removal of edges
finding: Stringified properties can miss type changes and checking reinsertions only can hide dangling edges
severity: significant
resolution: Compare JSON representations and check the removed edge directly after every cascade.
status: addressed
---
