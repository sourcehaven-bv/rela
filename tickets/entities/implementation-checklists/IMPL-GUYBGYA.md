---
id: IMPL-GUYBGYA
type: implementation-checklist
title: 'Implementation: Preserve list presentation on named queries and evaluate UI form drafts'
started: "2026-12-17"
completed: "2026-12-17"
status: done
---

## Verification

- [x] TestManualOrder_NamedQuery covers both move endpoints, rejected filters, independent users and pagination. TestListGroups_NamedQuery checks hidden properties and presentation ids.
- [x] TestFormCondition and TestInvalidFormConditions exercise typed comparisons, malformed expressions, disallowed names, regex and size limits. The public UI config package reached 90.8% statement coverage.
- [x] Run targeted HTTP, UI host and configuration tests, Go lint, architecture, comments and type limits. The repository-wide suites run in CI.
- [x] Review the diff for unwanted changes. Interactive UI testing belongs in the downstream application.
