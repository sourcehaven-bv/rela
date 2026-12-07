---
id: RR-4VYZOIA
type: review-response
title: Large integers miss becomes
finding: 'becomes: 9007199254740993 decoded through float64 and could not match the int64 value.'
severity: minor
resolution: Numbers compare exactly through big.Rat; test covers the value and its neighbor.
status: addressed
---
