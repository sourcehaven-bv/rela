---
id: RR-H7YHFG8
type: review-response
title: Type switches default rows to string
finding: syncmerge, openapi, mapimport, llmtask, apptest and testutil switches fall back to string.
severity: significant
resolution: 'Plan: syncmerge and mapimport and llmtask refuse rows; openapi emits an array of objects; fixtures handled.'
status: addressed
---
