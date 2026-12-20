---
id: RR-QESUNCA
type: review-response
title: Records avg and via avg round differently
finding: The records avg ignores a declared scale on the roll-up and can return -0.00.
severity: minor
reason: The records avg is existing behaviour outside this ticket; the guide now says it follows its own rule. Changing it alters stored dashboards and belongs with the records code.
status: deferred
---
