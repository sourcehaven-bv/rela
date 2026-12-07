---
id: RR-93GXFWS
type: review-response
title: Empty key means both absent and empty string
finding: KeyText returned "" for absent values and for an empty string; floats formatted inconsistently.
severity: minor
resolution: Point.Key is a pointer (nil for absent); KeyText returns ok; only strings, integers and booleans key.
status: addressed
---
