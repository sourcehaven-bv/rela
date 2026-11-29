---
id: RR-OU6LYA9
type: review-response
title: Proxy robustness gaps
finding: Upstream errors reset the connection; an https upstream silently goes out as http; chunked request bodies are dropped; streaming responses hang.
severity: minor
resolution: Upstream errors return 502; a non-http upstream is refused; the docstring notes buffering breaks streaming. Chunked request bodies are not supported, acceptable for a local reference.
status: addressed
---
