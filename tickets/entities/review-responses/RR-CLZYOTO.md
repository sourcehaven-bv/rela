---
id: RR-CLZYOTO
type: review-response
title: 'Unknown or old-binary rows: key fails open'
finding: 'RoleDef has no strict unmarshal; a typo or an older binary ignores rows: and the role reads every row. Consider a grammar that older binaries refuse (object entry in read:), plus strict RoleDef keys.'
severity: significant
resolution: The condition is an object entry in read/update/delete, which an older binary refuses. Unknown role keys fail the load.
status: addressed
---
