---
id: RR-0AGKV9N
type: review-response
title: The relation meta gate depends on faces the caller cannot read
finding: relationMetaDenial judges the raw row of every stored face, so a refusal shows a hidden face's content through a `when:`.
severity: significant
resolution: The meta gate uses the same source function and the unconditional verdict for hidden faces.
status: addressed
---
