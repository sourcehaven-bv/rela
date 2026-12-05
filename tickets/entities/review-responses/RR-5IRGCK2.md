---
id: RR-5IRGCK2
type: review-response
title: cellChanges compared cells by reference
finding: Object.is on cells would put array or object cells that are equal in value into every update and overwrite another user's edit of that cell.
severity: significant
resolution: diffRows compares cells with deepEqual; rowOps.test.ts covers an array cell equal in value.
status: addressed
---
