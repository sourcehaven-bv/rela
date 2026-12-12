---
id: TKT-PQSSJ37
type: ticket
title: Test transform read paths through the export API
kind: chore
priority: low
effort: xs
started: "2026-12-12"
completed: "2026-12-12"
status: done
---

## Description

Follow-up to TKT-CJHG1R8 (review response RR-T3ZN66O). No test ran an export
with `sandbox.read` through the HTTP handler, so a break in the project-root
wiring of the export handler would go unnoticed.

Add httpapi tests that export with a transform reading a listed project file,
and that a missing read path fails with a generic error that names no path.
