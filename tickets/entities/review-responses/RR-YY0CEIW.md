---
id: RR-YY0CEIW
type: review-response
title: Most of the cache key is untested
finding: Only another principal and a write were tested; dropping world, denied, day, members, unmatched or claims from the key would fail no test.
severity: significant
resolution: TestAnalyzeCache_KeyCoversEveryReadGateInput changes one input at a time (user, claim, world, denied, day, schema, policy, members, unmatched flag) and asserts a new key.
status: addressed
---
