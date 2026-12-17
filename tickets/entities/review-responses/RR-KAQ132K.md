---
id: RR-KAQ132K
type: review-response
title: Blame paths shift with list indexes
finding: Index-based paths move when an earlier step inserts an item.
severity: minor
resolution: 'Addressed in the design: blame derives from per-step change lists and uses identity keys where they exist, marking positional indexes.'
status: addressed
---
