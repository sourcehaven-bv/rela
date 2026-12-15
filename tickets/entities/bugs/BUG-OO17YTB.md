---
id: BUG-OO17YTB
type: bug
title: 'A very large page number is not refused'
description: 'The offset of a list read does not fit an integer when the page number is very large. The read then fails with a panic or returns the first page.'
priority: medium
effort: xs
why1: 'The offset is computed as (page-1) times per_page, which overflowed.'
why2: 'parseV1Pagination accepted every positive number, and gave page 1 for one that does not fit an integer.'
why3: 'per_page had an upper bound and page had none, because a page past the end is normally just empty.'
why4: 'Only the read over several types had a deepest page.'
why5: 'No test used a page number near the largest integer.'
prevention: 'parseV1Pagination returns an error, so a new paged route has to handle it. A test covers each list route.'
started: "2026-12-14"
completed: "2026-12-14"
status: done
---

## Description

The list reads and the flow task and run lists share one parser for `page`. It
had no upper bound, so the offset could overflow. The list of remote conflicts
uses it too, but checked the page itself.

## Fix

The parser refuses such a page with `400 invalid_page`. Fixed in TKT-6N63RJ1.

Found in the review of TKT-6N63RJ1.
