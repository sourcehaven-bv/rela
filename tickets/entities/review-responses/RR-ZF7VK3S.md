---
id: RR-ZF7VK3S
type: review-response
title: No test for negated traversal with one type denied
finding: '[security] No test pins not related(...) when one target type is denied.'
severity: minor
resolution: A denied type yields an empty per-type answer (TestAnswer_UntypedUnionOrsOneGatedAnswerPerType); negation is the engine's NOT over that answer as for a typed traversal.
status: addressed
---
