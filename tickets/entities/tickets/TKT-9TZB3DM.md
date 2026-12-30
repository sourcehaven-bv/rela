---
id: TKT-9TZB3DM
type: ticket
title: Report migration readiness and pending data-only files to CI
kind: enhancement
priority: high
effort: m
started: "2026-12-30"
completed: "2026-12-30"
status: done
---

Add JSON status for deployment preflight and an optional strict check that
catches pending migrations even when the shape is unchanged. Preserve current
human output and default exit behavior. No row samples or values.
