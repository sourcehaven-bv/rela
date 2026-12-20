---
id: REV-0DLKO16
type: review-checklist
title: 'Review: Search structured filters and sort: match hidden field values'
started: "2026-12-20"
completed: "2026-12-20"
status: done
---

## Automated Checks

- [x] The HTTP corpus regression failed before the change and passed on both structured and free-text queries, including position, multiple sort keys and a permitted admin query.

## Manual Review

- [x] The gate precedes store planning, Go fallback and group counts. It reads schema and field grants without fetching result rows.
