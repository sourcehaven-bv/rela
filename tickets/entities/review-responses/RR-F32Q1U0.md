---
id: RR-F32Q1U0
type: review-response
title: "Proxy drops chunked request bodies"
finding: "A chunked POST reached rela with no body because the proxy read only Content-Length."
severity: significant
resolution: "Chunked requests get 411; verified with curl."
status: addressed
---
