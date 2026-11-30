---
id: TKT-OQ1WSUL
type: ticket
title: Type list rows per entity type in the OpenAPI spec
kind: enhancement
priority: low
effort: s
status: backlog
---

## Description

In the generated OpenAPI spec, every list response uses the shared
`ListResponse` schema, whose rows are the generic `Entity` with `properties:
{additionalProperties: {}}`. A client generated with openapi-typescript
therefore types `data[i].properties.status` as `unknown`, while a single-entity
GET types it as the schema's enum.

Give each type's list a row schema built from its properties (partial, like the
single-entity response), so list rows are typed. Then drop the "not typed yet"
note from docs/typescript-client.md.
