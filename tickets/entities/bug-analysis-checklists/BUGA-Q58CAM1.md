---
id: BUGA-Q58CAM1
type: bug-analysis-checklist
title: 'Analysis: analyze all reports a clean run when rows could not be checked'
started: "2026-12-14"
completed: "2026-12-14"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Reproduction

A project with one validation rule and one git-crypt file without the key: the
JSON counted no unread row. With a file that does not parse, `rela analyze all`
panicked. Both were run with the installed binary.

- [x] Bug reproduced locally
- [x] Minimal reproduction steps documented
- [x] Environment/conditions noted

## Root Cause

- [x] Immediate cause identified (why1)
- [x] Contributing factors found (why2-3)
- [x] Systemic cause explored (why4-5)

## Fix Planning

Count unread rows and relation property errors in `Summary`, derive the JSON
status and exit code from the same counts, and keep the summary on an incomplete
scan. MCP `analyze` and HTTP `_analyze` do not use `Summary`; both already
report unread rows.

- [x] Fix approach determined
- [x] Regression test planned
- [x] Related areas checked for similar issues
