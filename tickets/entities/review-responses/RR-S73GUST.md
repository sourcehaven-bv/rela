---
id: RR-S73GUST
type: review-response
title: An as-of read judges a branch on an entity that reuses the id
finding: Branch properties are judged on the row stored now. When the entity was deleted and another took its id, the new entity's values admitted the old row.
severity: significant
resolution: 'A branch property matches nothing when the versions show that the row was deleted after the read instant. The case is in the instant conformance suite. A rename needs no check: the stores never give a renamed id to another entity.'
status: addressed
---
