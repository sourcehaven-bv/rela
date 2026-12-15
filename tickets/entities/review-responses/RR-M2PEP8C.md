---
id: RR-M2PEP8C
type: review-response
title: Static filters of a query could be ignored or widened
finding: A filter without a value was skipped, and two filters with one property and operator were joined into one value, so two in filters gave the union.
severity: significant
resolution: 'Config validation refuses both. Test: TestValidateQueriesRefusesUnworkable.'
status: addressed
---
