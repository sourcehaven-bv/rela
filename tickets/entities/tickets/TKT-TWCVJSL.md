---
id: TKT-TWCVJSL
type: ticket
title: Share OpenAPI generation across simultaneous cold requests
kind: refactor
priority: medium
effort: s
started: "2026-12-30"
completed: "2026-12-30"
status: done
---

Seven simultaneous GenerateJSON calls each serialized the same model in three
independent local runs. Share builds while retaining realtime and schema cache
invalidation.
