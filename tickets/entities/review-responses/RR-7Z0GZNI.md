---
id: RR-7Z0GZNI
type: review-response
title: Row-ref checks still asked the gate once per ref
finding: 'refuseHiddenStoredRefs and checkAddedRefs called familyReadable per referenced id: one store call per ref under a relation-scoped grant.'
severity: minor
resolution: readableFamilies asks the gate once for every referenced family.
status: addressed
---
