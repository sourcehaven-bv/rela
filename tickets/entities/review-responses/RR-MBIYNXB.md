---
id: RR-MBIYNXB
type: review-response
title: 'A value that is not valid text gives a 500 on PostgreSQL'
finding: 'A NUL character or invalid UTF-8 reaches the database, which refuses it.'
severity: minor
resolution: 'Every list read refuses such a value with 400. Pinned by TestQueryRows_RefusesUndeclared and TestListReads_RefuseAnUnusableQuery.'
status: addressed
---
