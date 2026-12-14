---
id: RR-61P1XJO
type: review-response
title: Requests opened without WithRequest miss the mode
finding: The policy map and the watcher use a Request that is not attached through WithRequest, so a ctx-only mode would be lost.
severity: significant
resolution: The mode is compiled into the Request's ceiling, and Request.AuthorizeWrite checks it.
status: addressed
---
