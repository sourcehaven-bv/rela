---
id: RR-9FN9AET
type: review-response
title: A very high stored number can block creates
finding: The next number follows any stored value that fits the format, up to the int64 maximum. A value stored before the property became a sequence can use up the numbers, and creates then fail.
severity: minor
resolution: Stored numbers of more than 15 digits after leading zeros are ignored in all stores. Pinned by the store conformance test IgnoresAnImplausiblyHighNumber.
status: addressed
---
