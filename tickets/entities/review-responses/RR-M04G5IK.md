---
id: RR-M04G5IK
type: review-response
title: blockFields constant lives in searchscope.go
finding: The constant is used by the resolver too.
severity: nit
reason: It sits with the other block-name logic it was added beside. Moving it is cosmetic.
status: wont-fix
---
