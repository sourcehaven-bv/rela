---
id: TKT-SUIEDJ0
type: ticket
title: 'Property test: mention menu with late rows'
kind: test
priority: medium
effort: s
status: wont-fix
---

## Description

Property over mentionPlan.ts and the highlight state with a scheduler: Enter
inserts the highlighted row or nothing while rows arrive late.
frontend/AGENTS.md records four defects here.

Part of the SPA property-testing plan. Start after TKT-7LTLHW3 merges; it
provides the fake API, the contract test and the scheduler setup.

## Disposition

The mentionPlan.ts scheduler and editor tests moved to rela-deck with the UI
split (#335). Any remaining client work belongs there. This closes only the
rela-side request.
