---
id: RR-BPDUVC8
type: review-response
title: Empty preconditions object sent when a row has no token
finding: 'A row without tokens sends preconditions: {properties: {}}.'
severity: nit
resolution: 'Fixed in the TKT-0KD2KP5 branch: the key is omitted when no token exists.'
status: addressed
---
