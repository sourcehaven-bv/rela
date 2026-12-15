---
id: RR-73T83WL
type: review-response
title: 'The new route has no budget test'
finding: 'The rules for collection reads ask for a test that pins the number of store calls.'
severity: minor
resolution: 'TestQueryRows_StoreCalls pins the calls for a plain read, a sort on modified, an anchor and an include, at two page sizes and two store sizes.'
status: addressed
---
