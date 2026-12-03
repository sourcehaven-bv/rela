---
id: RR-26YW3O1
type: review-response
title: Mixed row key namespaces
finding: Rows with and without _self could share one key space.
severity: nit
resolution: A page that mixes them falls back to live:changed; parse test case added.
status: addressed
---
