---
id: RR-29OJX6D
type: review-response
title: 'Design: Plan details that do not match the code'
finding: writeCreate already goes through createCoreOnce, the sqlite export writes markdown and has no place for counters, and both stores are at their method limit.
severity: minor
resolution: The plan removes the second call, documents the export limit, lists the import test and uses a provider accessor.
status: addressed
---
