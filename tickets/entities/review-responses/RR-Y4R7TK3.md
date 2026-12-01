---
id: RR-Y4R7TK3
type: review-response
title: Decimal and number hook output stays a string
finding: typed converts integer and boolean only.
severity: minor
reason: Decimals are stored as text already (storeDecimalsAsText) and validation reports a bad number; follow-up if a float type needs it.
status: deferred
---
