---
id: RR-3C0DFS0
type: review-response
title: Group ids are bare ids while delta rows use _self
finding: On a faced type a client cannot match meta.groups ids to row keys.
severity: significant
resolution: The docs tell clients to split order by the length of each group's ids; data and order are in group order. ListGroup is unchanged.
status: addressed
---
