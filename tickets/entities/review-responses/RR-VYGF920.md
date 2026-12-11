---
id: RR-VYGF920
type: review-response
title: Type-keyed route with a multi-type list id undefined
finding: requestViewCondition and manualListFor read the list id from any /{plural} request.
severity: minor
resolution: GET /{plural}?list_id=<multi-type list> answers 400 naming the list route. Tested.
status: addressed
---
