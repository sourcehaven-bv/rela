---
id: RR-MK2X64A
type: review-response
title: tableCells computed for oversize chunks
finding: Harmless O(n) work on chunks escaped anyway.
severity: nit
reason: Linear cost on at most 32 KiB; not worth a branch.
status: wont-fix
---
