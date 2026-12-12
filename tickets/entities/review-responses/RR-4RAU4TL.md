---
id: RR-4RAU4TL
type: review-response
title: primeRowRefs memoizes a failed batch
finding: A transient batch error would be memoized as unreadable for the request.
severity: nit
resolution: 'Superseded by code review: unanswered types are memoized as unreadable again, because leaving them unprimed made every row ask the store on a gate error (collection-reads.md).'
status: addressed
---
