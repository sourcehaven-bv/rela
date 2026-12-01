---
id: RR-OFMW1CU
type: review-response
title: Body read errors not mapped
finding: res.text() failures escaped as raw errors.
severity: significant
resolution: parseBody maps them to RelaNetworkError.
status: addressed
---
