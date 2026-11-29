---
id: RR-LSYI532
type: review-response
title: Comment in sort function body
finding: sort.go had a comment inside compareByPropDef, against code-comments.md.
severity: nit
resolution: Moved the reason to the function doc; callers use SliceStable.
status: addressed
---
