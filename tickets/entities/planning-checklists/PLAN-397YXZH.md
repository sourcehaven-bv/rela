---
id: PLAN-397YXZH
type: planning-checklist
title: 'Planning: Create a disposable playground with linked starter records'
started: "2026-12-30"
completed: "2026-12-30"
status: done
---

## Understanding
- [x] Create a fresh local project with realistic linked examples for any starter and print the project path. Never seed the working project or a configured production database.
## Approach
- [x] Use a private temporary directory and the bundled starter data. Build local project services at that exact directory, create rows through the entity manager and test that the caller project stays unchanged.
## Risk Assessment
- [x] Refuse builds that cannot guarantee isolated files. Retain the successful project for reuse and clean up only the temporary directory created by this invocation on failure.
