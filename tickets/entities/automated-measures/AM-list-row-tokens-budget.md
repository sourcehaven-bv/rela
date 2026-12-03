---
id: AM-list-row-tokens-budget
type: automated-measure
title: List row tokens cost a fixed number of verdict lookups per page
description: A budget test that counts related() lookups for row tokens on a page and fails when it grows with the row count.
kind: test
location: internal/httpapi (budget test on the list handler)
status: proposed
---
