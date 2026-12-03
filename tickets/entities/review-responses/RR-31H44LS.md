---
id: RR-31H44LS
type: review-response
title: One principal can take every stream slot
finding: maxStreams (1024) is a global cap. A single signed-in user can open 1024 streams and lock out everyone else. Add a per-principal cap keyed on the stamped principal and keep the global cap as a backstop.
severity: significant
status: open
---
