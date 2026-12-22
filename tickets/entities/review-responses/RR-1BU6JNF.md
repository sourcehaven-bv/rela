---
id: RR-1BU6JNF
type: review-response
title: Other consumers do not recognise the error
finding: Flow requests, remote sync, subscriptions and entity copies treat it as a fault.
severity: minor
resolution: Flow requests and remote sync now treat it as a refusal. A feed is XML, which cannot hold a NUL. A copy fails only for a row written before BUG-X7ICNM.
status: addressed
---
