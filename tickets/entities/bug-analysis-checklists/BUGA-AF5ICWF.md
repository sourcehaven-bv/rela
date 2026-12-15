---
id: BUGA-AF5ICWF
type: bug-analysis-checklist
title: 'Analysis: CalDAV answers reveal whether a guessed hidden value is right'
started: "2026-12-14"
completed: "2026-12-14"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Reproduction

- [x] Bug reproduced locally: `TestCalDAV_HiddenValueIsNotGuessable` fails without the fix
- [x] Minimal reproduction steps documented: in the bug description
- [x] Environment/conditions noted: any backend; needs a `visible:` block that hides a property the collection maps

## Root Cause

- [x] Immediate cause identified (why1)
- [x] Contributing factors found (why2-3)
- [x] Systemic cause explored (why4-5)

## Fix Planning

- [x] Fix approach determined: compare with the served to-do; the threat model and alternatives are in the bug description
- [x] Regression test planned: one request against rows that differ only in the hidden value, and a round trip of the served to-do
- [x] Related areas checked for similar issues: the other comparisons with a raw row in `internal/httpapi`