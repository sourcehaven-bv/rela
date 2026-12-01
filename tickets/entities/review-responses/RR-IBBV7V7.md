---
id: RR-IBBV7V7
type: review-response
title: 'Design: local options cannot see the listener'
finding: Handler returns an http.Handler; a no-listener guard is unenforceable.
severity: critical
resolution: 'Local behaviour is structural: only OpenLocal has it; it takes no network identity settings; archguard pins relaserver never calls it; trust statement added.'
status: addressed
---
