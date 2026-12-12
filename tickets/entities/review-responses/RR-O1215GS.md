---
id: RR-O1215GS
type: review-response
title: A12 ignored relation_writes in scope grants
finding: A scope with only relation_writes was never reported when no baseline closes any write verb.
severity: minor
resolution: unreachableTargets reports relation_writes entries when no baseline narrows a write verb (closesWrites). Table test added.
status: addressed
---
