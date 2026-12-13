---
id: RR-5AU161J
type: review-response
title: Copy-only trigger into a new entity evaluates related() on a fresh id
finding: A trigger fired only by on.copy also fires on the create of a new target; related() there is always false, as on on.created.
severity: minor
resolution: Refused at load like on.created (copiesIntoNew); flows guide lists it; load test added.
status: addressed
---
