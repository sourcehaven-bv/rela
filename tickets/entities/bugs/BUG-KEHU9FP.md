---
id: BUG-KEHU9FP
type: bug
title: 'The sort of a list read has no limit on its properties'
description: 'A list read accepts any number of sort properties, also repeated ones. Each costs work per row, and PostgreSQL refuses a query with too many.'
priority: medium
effort: xs
why1: 'parseSortParam returned one sort key for each part of the parameter.'
why2: 'A repeated property was kept, although it can never change the order.'
why3: 'An unknown property sorts as a missing value, so the schema did not limit the number either.'
why4: 'The length of the parameter was seen as a matter for the web server.'
why5: 'No test or rule asked for a limit on the work that one parameter causes.'
prevention: 'The parser drops repeats and the field gate, which every list read passes, refuses more than 100 properties. Tests pin both.'
started: "2026-12-14"
completed: "2026-12-14"
status: done
---

## Description

`sort` on the list reads takes a list of properties without a limit.

## Fix

A property that is named again is left out, because rows that reach it are equal
on that property. It is not refused, since a configured `sort:` can repeat a
property and clients send that on. More than 100 properties give `400`. Fixed in
TKT-6N63RJ1.

Found in the review of TKT-6N63RJ1.
