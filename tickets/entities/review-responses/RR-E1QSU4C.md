---
id: RR-E1QSU4C
type: review-response
title: As-of search judged by the live field rule
finding: An as_of read redacts by the historical rule; FieldVisibleOnEveryRow ignores it.
severity: significant
resolution: gateSearchQuery uses FieldValueVisibleOnEveryRow when IsHistoricalSubject holds; TestGateSearchQuery covers it. The list gate and replaceHiddenSort use the same rule through visibleForRead.
status: addressed
---
