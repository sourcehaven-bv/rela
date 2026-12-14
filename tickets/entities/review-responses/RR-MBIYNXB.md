---
id: RR-MBIYNXB
type: review-response
title: 'A value that is not valid text gives a 500 on PostgreSQL'
finding: 'A NUL character or invalid UTF-8 reaches the database, which refuses it.'
severity: minor
resolution: 'A query read refuses such a value in any parameter with 400. Pinned by TestQueryRows_RefusesUndeclared.'
status: addressed
---
