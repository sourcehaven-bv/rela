---
id: TKT-ALO5SNM
type: ticket
title: 'Guide: typed TypeScript client from the OpenAPI spec'
kind: docs
priority: medium
effort: s
started: "2026-11-29"
completed: "2026-11-29"
status: done
---

## Description

Document how to get a typed TypeScript client for a rela project from its own
OpenAPI spec (`GET /api/v1/_openapi.json`) with `openapi-typescript` and
`openapi-fetch`. Verify the spec first by listing, creating and updating an
entity with the generated client; fix spec problems or file tickets.

Cover auth (cookie, JWT header), problem+json errors and paging. Link the guide
from the API reference and add it to the site nav.
