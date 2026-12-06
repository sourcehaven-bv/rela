---
id: RR-9CKYQ81
type: review-response
title: Run count and cross-file helpers in reference-model test
finding: Consider a soak mode and note reliance on helpers from other test files.
severity: nit
reason: 1500 seeds take about one second; REFMODEL_SEED covers reruns. Sharing package test helpers is the existing convention.
status: wont-fix
---
