---
id: IMPL-FWQQ5SK
type: implementation-checklist
title: 'Implementation: Move a readable item within one personal pile'
started: "2026-12-17"
completed: "2026-12-17"
status: done
---

## Verification

- [x] Add an owner-scoped move transaction for personal piles in KV and PostgreSQL. Reuse the current order for capacity and retain item metadata.
- [x] Pass pile, HTTP, public API snapshot and API wire tests. Run PostgreSQL conformance in an isolated database, including promotion followed by overflow.
- [x] Verify exact visible face addresses, other owners, missing neighbors and declared piles. Exercise the API from a local Sail server.
- [x] Document the 500 item guard and regenerate the guide.
