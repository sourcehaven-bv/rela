---
id: RR-VU0R6C8
type: review-response
title: A hidden source property can make a guard rule pass
finding: 'Rules ran on the redacted source while the copy wrote the raw row, so a when: on a hidden property never applied and a then: asserting emptiness passed.'
severity: significant
resolution: The checker refuses with rule_unchecked when the redacted source withholds any property; documented. TestCopyChecks_HiddenSourcePropertyRefusesUnchecked pins it (a mutation removing the check lets the copy through).
status: addressed
---
