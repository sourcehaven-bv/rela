---
id: PLAN-SKL3192
type: planning-checklist
title: 'Planning: Give new projects executable starters and a configuration health report'
started: "2026-12-29"
completed: "2026-12-29"
status: done
---

## Understanding
- [x] Preserve plain init and exercise bundled schemas, repeat initialization, invalid names and valid and broken configuration in JSON and text. No external downloads or runtime probes.

## Approach
- [x] Reuse projectsetup.InitializeWithFS, Validate and examples/todo-app schema syntax. Kong and Go embed already cover the need. Pass the built-in schema into existing initialization. Expose projectsetup diagnostics through internal/cli/doctor.go. Document both commands in the CLI guide and README.

## Risk Assessment
- [x] Restrict names before filesystem operations, preserve existing schema rejection, avoid reporting dependent checks as successful after a schema error. Exercise CLI in temporary directories. Medium effort.
