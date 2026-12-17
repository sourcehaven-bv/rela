---
id: PLAN-5OODHAA
type: planning-checklist
title: 'Planning: Move a readable item within one personal pile'
started: "2026-12-17"
completed: "2026-12-17"
status: done
---

## Scope and acceptance

- [x] Place one readable item relative to a different readable neighbor in an ordinary personal pile. Test separate piles, separate owners and explicit faces. Exclude declared piles and shared project priority.

## Design review

- [x] Compare the existing pile stores with manual list ordering. A separate list preference would leave navigation and exports inconsistent. Move items inside the pile.
- [x] Require exact addresses from the readable projection in piles_handler.go. Return the same result for unknown and unreadable addresses. Check owner, membership and declared status again in each backend.
- [x] Reuse the KV write lock and PostgreSQL owner lock. Lock affected rows and permute the existing sequence values. No schema migration. Test both stores through pilestest.
- [x] Document the API and capacity behavior. Small enhancement. Reviewed directly against pile storage, read and removal paths. Separate research and design commands unavailable.
