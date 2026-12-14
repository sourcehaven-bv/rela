---
id: RR-JPU5GJG
type: review-response
title: Proposing script can write through rela's own HTTP port
finding: A script with the http capability can call a webhook or a header-identity server on loopback as someone else.
severity: significant
resolution: In proposal mode http refuses loopback and private addresses. rela's public address stays reachable; the docs and audit finding A18 say so.
status: addressed
---
