---
id: RR-CBKWXF8
type: review-response
title: Canonical writes must truncate in UTC
finding: An offset value can cross midnight; the stored date must be the UTC date.
severity: significant
resolution: CanonicalDate uses t.UTC(); test with offset across midnight; docs mention precision loss.
status: addressed
---
