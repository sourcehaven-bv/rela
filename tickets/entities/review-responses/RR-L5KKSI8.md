---
id: RR-L5KKSI8
type: review-response
title: First stream wake can be lost
finding: The Halyard server calls Topics before Hub.Subscribe. A write that lands between the initial Page and the subscribe produces no wake, so the client misses it until an unrelated change.
severity: significant
status: open
---
