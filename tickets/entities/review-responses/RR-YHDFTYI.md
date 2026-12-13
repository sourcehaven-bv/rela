---
id: RR-YHDFTYI
type: review-response
title: Rule parse and eval failures pass silently
finding: 'Unparsable when:/then: return an empty result; when: eval errors mean does not apply.'
severity: significant
resolution: Assembly parses and compiles every guard rule's filters and conditions and refuses to start on failure. Runtime eval errors keep the validation semantics; documented.
status: addressed
---
