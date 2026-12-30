---
id: IMPL-D4OVR5Z
type: implementation-checklist
title: 'Implementation: Compare working configuration against a Git revision'
started: "2026-12-30"
completed: "2026-12-30"
status: done
---

## Development
- [x] Add --ref to host diffs and compare the captured YAML trees and schema projections. Fail if a revision, schema or comparison cannot be read.
## Quality
- [x] Test working trees in subdirectories, changed property types, moved includes, filters and missing revisions. Preserve the existing step output.
