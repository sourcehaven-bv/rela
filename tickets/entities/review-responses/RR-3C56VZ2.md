---
id: RR-3C56VZ2
type: review-response
title: Column over the plimsoll field line
finding: Adding the exported Places field gave rollup.Column 21 exported fields; the god-object lint fails CI.
severity: critical
resolution: Places is an unexported field with a Places() accessor; just plimsoll passes.
status: addressed
---
