---
id: RR-TDAY1R1
type: review-response
title: Policy interface as map key can panic
finding: A non-comparable ACL implementation as a map key would panic.
severity: minor
resolution: A policy value that is not comparable (reflect.Value.Comparable) is not cached; TestAnalyzeCache_DoesNotCacheAnUncomparablePolicy.
status: addressed
---
