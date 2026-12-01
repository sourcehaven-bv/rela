---
id: RR-K5QFH12
type: review-response
title: 'Runtime guard against serving OpenLocal on a network listener'
finding: 'An archguard test cannot stop another repo from serving the local-trust handler over the network.'
severity: critical
resolution: 'Design: the OpenLocal handler refuses with 403 any request carrying http.LocalAddrContextKey (set by net/http servers, not by the Wails asset server); test with httptest.NewServer.'
status: addressed
---
