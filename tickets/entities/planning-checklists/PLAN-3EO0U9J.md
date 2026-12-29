---
id: PLAN-3EO0U9J
type: planning-checklist
title: 'Planning: Trace direct schema field references in app configuration'
started: "2026-12-29"
completed: "2026-12-29"
status: done
---

## Understanding
- [x] Index direct property paths in typed lists, forms and kanbans. Validate target and order results. Explicitly label the limited coverage.

## Approach
- [x] Reuse config.Loader, projectsetup.MigrateDataEntry, dataentryconfig.Config and List.RowTypes. No new dependencies. Add a read-only subcommand next to config blame and document it in the CLI reference.

## Risk Assessment
- [x] Use the loaded configuration only. No raw file paths, values or script execution. Test repeated names, ordered output, wizard steps, unknown types and malformed input. Avoid claims about indirect use. Medium effort.
