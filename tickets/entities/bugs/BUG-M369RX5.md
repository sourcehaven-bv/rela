---
id: BUG-M369RX5
type: bug
title: TestGoldenParity pile routes fail with -tags postgres
description: With -tags postgres TestGoldenParity fails on 13 pile routes (piles list empty and pile GETs 404). The golden fixture seeds piles into the cache-directory KV file but the postgres build gives a non-pgstore store an in-memory piles backend on purpose (multi-tenant safety), so the seeded piles are never read. The goldens and the backend are right; the fixture is wrong.
priority: medium
why1: 'The golden fixture writes its piles to the cache-directory KV (kvpiles over .rela), but under -tags postgres appbuild wires an in-memory piles backend for the fixture memstore, so the app reads an empty piles store: lists come back empty and pile routes 404.'
why2: 'storePilesFor on the postgres build refuses the cache-directory KV for any non-pgstore store on purpose: that directory belongs to the project, not the schema, so tenants would share one piles document.'
why3: seedGoldenPiles assumed the default build backend choice instead of handing its store to the app; Collaborators had no way to inject a piles backend, unlike comments and channels.
why4: The goldens were recorded and are checked in CI only on the default build, so the postgres-tag divergence went unnoticed.
why5: Test fixtures that seed a backend by writing to where they expect production to look couple the test to one build tag; there is no rule that fixtures inject the backends they seed.
prevention: Collaborators.Piles lets a fixture inject the piles store it seeds, so the golden corpus is independent of the build tag. Fixtures should inject seeded backends through collaborators rather than relying on the default build wiring.
started: "2026-11-29"
completed: "2026-11-29"
status: done
---

CI follow-up: dropped an inline comment in NewFromCollaborators that tripped the comment-body ratchet.
