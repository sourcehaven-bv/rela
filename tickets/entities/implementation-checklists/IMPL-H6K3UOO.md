---
id: IMPL-H6K3UOO
type: implementation-checklist
title: 'Implementation: Fold id prefix case in gap analysis'
started: "2026-12-20"
completed: "2026-12-20"
status: done
---

## Development

- [x] Uppercase declared and parsed prefixes for gap grouping, manual exclusion and HTTP type lookup.

## Quality

- [x] The mixed-case regressions failed with DOC-002 before the change. Both now report only NT-002. The analysis suite and HTTP analyze tests passed.
