---
id: IMPL-0GH9S9U
type: implementation-checklist
title: 'Implementation: Search structured filters and sort: match hidden field values'
started: "2026-12-20"
completed: "2026-12-20"
status: done
---

## Development

- [x] Check each structured property filter and sort against the every-row field rule before dispatching a page or a position query.

## Quality

- [x] The HTTP corpus regression failed before the change and passed on both structured and free-text queries, including position, multiple sort keys and a permitted admin query.
