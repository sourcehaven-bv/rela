---
id: RR-9YG2IKQ
type: review-response
title: 'Security: end spec item can be the recipient''s own record'
finding: 'end: source without about: target (or end: target with it) makes the pile item the recipient''s own record, which reveals a relation to a record they may not read.'
severity: significant
resolution: Load error unless the item is the relation's other end (notifyEndItemErrors); check_test cases; docs updated.
status: addressed
---
