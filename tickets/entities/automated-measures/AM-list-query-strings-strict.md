---
id: AM-list-query-strings-strict
type: automated-measure
title: 'Test: a list read refuses an unusable query string'
description: 'TestListReads_RefuseAnUnusableQuery sends malformed and non-text query strings to each list route and expects 400.'
kind: test
location: internal/httpapi/pagination_test.go
status: active
---
