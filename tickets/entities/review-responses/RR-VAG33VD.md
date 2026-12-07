---
id: RR-VAG33VD
type: review-response
title: Shared helpers in feature files
finding: routeJSON and a duplicate entity decoder lived in feature tests.
severity: minor
resolution: routeJSON moved to test_helpers_test.go; decodeEntityResponse reused.
status: addressed
---
