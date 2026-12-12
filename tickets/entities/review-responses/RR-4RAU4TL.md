---
id: RR-4RAU4TL
type: review-response
title: primeRowRefs memoizes a failed batch
finding: A transient batch error would be memoized as unreadable for the request.
severity: nit
resolution: Only answered types are memoized; unanswered ones are asked again on read.
status: addressed
---
