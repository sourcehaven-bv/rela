---
id: BUG-PNSQUSJ
type: bug
title: 'A list read answers an unusable query string with other rows or a 500'
description: 'A list read drops a part of the query string it cannot parse, so the filter in it does not apply. A filter value that is not valid text gives a 500 on PostgreSQL.'
priority: medium
effort: xs
why1: 'The handlers read the query with a function that drops a malformed part without an error.'
why2: 'A value went to the database without a check that it is text.'
why3: 'Clients encode their requests, so neither case came up in use.'
why4: 'The rule that a malformed filter is a 400 was applied to the filter key only.'
why5: 'No test sent a malformed query string to a list route.'
prevention: 'The list routes parse the query strictly, and the field gate, which every list read passes, refuses a value that is not text.'
started: "2026-12-14"
completed: "2026-12-14"
status: done
---

## Description

The list reads, the list export and the search read their query string without
an error for a part they could not use. The ACL still applied to the rows.

## Fix

They answer `400`. Fixed in TKT-6N63RJ1.

Found in the review of TKT-6N63RJ1.
