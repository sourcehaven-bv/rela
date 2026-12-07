---
id: RR-4VYZOIA
type: review-response
title: Large integers miss becomes
finding: 'becomes: 9007199254740993 decoded through float64 and could not match the int64 value.'
severity: minor
resolution: Numbers compare exactly through metamodel.CompareDecimals, which rejects exponents and caps the text length; tests cover the value, its neighbor and 1e999999.
status: addressed
---
