---
id: RR-7RDB03W
type: review-response
title: Decimals compared as text
finding: 'A decimal is stored as text such as 12.50; the first fix compared it as a string, so 12.50 and 12.5 differed and becomes: 2.5 missed a stored 2.50.'
severity: significant
resolution: Decimal properties compare through metamodel.CompareDecimals for change detection and becomes/from; tests cover text and float64 forms.
status: addressed
---
