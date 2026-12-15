---
id: BUGA-Q2JK46U
type: bug-analysis-checklist
title: 'Analysis: Error output of a command run has no size limit'
started: "2026-12-14"
completed: "2026-12-14"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Reproduction

- [x] Bug reproduced locally
- [x] Minimal reproduction steps documented
- [x] Environment/conditions noted

## Root Cause

- [x] Immediate cause identified (why1)
- [x] Contributing factors found (why2-3)
- [x] Systemic cause explored (why4-5)

## Fix Planning

- [x] Fix approach determined
- [x] Regression test planned
- [x] Related areas checked for similar issues

## Evidence

- Without the fix, a script that writes 3 MB to stderr gives an error text of
3,000,014 bytes. A 3 MB line on stdout or stderr makes the run hang.
- Approach: keep the end of stderr in a buffer with a fixed size, and read past
the rest of a long line.
- Threats: a script that repeats untrusted data can fill the memory of the server
or block a job slot. The limits cover stderr, error text, line length, files and
labels. They do not cover a cancelled run whose child process keeps the pipes
open; that is a separate bug.
