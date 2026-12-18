---
id: AM-search-admits-every-hit
type: automated-measure
title: 'Test: the index search returns every hit'
description: 'TestIndex_SearchAdmitsEveryHit pins that rows the reader may not see do not push out a readable row, with more hidden rows than the old cap of 10,000.'
kind: test
location: internal/search/bleveindex/wildcard_test.go
status: active
---
