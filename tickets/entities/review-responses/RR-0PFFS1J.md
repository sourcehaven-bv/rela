---
id: RR-0PFFS1J
type: review-response
title: Proxy forwards a client-sent assertion header
finding: The proxy copied client headers into a case-sensitive dict before setting its own assertion, so a lowercase client header survived and rela verified the client's token first.
severity: significant
resolution: Incoming headers matching the assertion header case-insensitively are dropped; the docstring says this is required.
status: addressed
---
