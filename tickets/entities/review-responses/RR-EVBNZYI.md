---
id: RR-EVBNZYI
type: review-response
title: List empty-value forms do not compile
finding: tags= / tags!= emitted == nil or == '' which lists cannot take, so a valid schema refused to load.
severity: critical
resolution: Lists use len(...) == 0 / > 0; a bare empty string binds as an empty list; non-string lists fall back to the legacy matcher. Parity test covers lists.
status: addressed
---
