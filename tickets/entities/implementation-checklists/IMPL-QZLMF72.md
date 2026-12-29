---
id: IMPL-QZLMF72
type: implementation-checklist
title: 'Implementation: Give new projects executable starters and a configuration health report'
started: "2026-12-29"
completed: "2026-12-29"
status: done
---

## Development
- [x] Reuse projectsetup validation and the initialization path for all bundled schemas. Reject invalid names and pre-existing projects. Tests cover each schema and repeat initialization.
- [x] Execute the README walkthrough in a temp project and assert structured output for invalid ACL and schema files.

## Quality
- [x] Manually ran the task walkthrough and checked text and JSON. Corrected the blank starter after its empty entity map failed validation. Tests for initialization and diagnostics passed.
- [x] Reviewed configuration dependencies and embedded paths. The command does not open a data store. Architecture lint passed.
