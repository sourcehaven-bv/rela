---
id: RR-4U8QH2W
type: review-response
title: The retry test does not reach the retry
finding: The test store returns a pointer to UniquePropertyError, but the stores return the value, so the test passes through another path.
severity: nit
resolution: The test store returns the value.
status: addressed
---
