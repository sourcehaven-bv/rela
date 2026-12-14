---
id: AM-page-number-bounded
type: automated-measure
title: 'Test: a page past the integer range is refused'
description: 'TestPagination_RefusesAPageThatOverflows reads each list route with page numbers whose offset overflows and expects 400 invalid_page.'
kind: test
location: internal/httpapi/pagination_test.go
status: active
---
