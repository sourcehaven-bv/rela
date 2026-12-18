---
id: PLAN-8KRO1AU
type: planning-checklist
title: 'Planning: Open named dashboards in a sidebar flyout and configure sidebar controls'
started: "2026-12-17"
completed: "2026-12-17"
status: done
---

## Scope and design review

- [x] Reuse the navigation destination validator and existing sidebar wire response. A named dashboard keeps its href. Other destinations still reject flyout.
- [x] Validate the three new builtins against the central list. The existing permission filter determines their presentation.
- [x] No new store reads or dependencies. The client uses existing gated dashboard and pile endpoints.
- [x] Test explicit dashboard, default dashboard, empty destination, list behavior and the mapped link. Validate the integrated Atlas configuration.
- [x] Document the new settings in the data entry guide. An older client needs upgrading before enabling these options.
