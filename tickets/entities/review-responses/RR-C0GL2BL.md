---
id: RR-C0GL2BL
type: review-response
title: Reuse the per-call Lua wrapper
finding: A second wrapper mechanism for the mode would drift from the one that binds the instant.
severity: minor
resolution: The mode guard is a separate wrapper in lua/writemode.go. Both wrappers call the binding through callWrapped.
status: addressed
---
