---
id: TKT-95G09TE
type: ticket
title: Correct the analyze exit codes in the testing guide
kind: chore
priority: low
effort: xs
started: "2026-12-15"
completed: "2026-12-15"
status: done
---

## Description

The "Exit codes" section of the testing guide says `analyze validations`,
`analyze properties` and `analyze all` exit with 2 when a file cannot be parsed.
Only `analyze all` does so for a relation file; `properties` and `validations`
skip it and exit with 0. The CI example in the same section fails only on the
JSON `status`, but `properties` and `validations` report `success` with exit 2
for an unreadable entity file, so the example passes. The GitHub Actions example
has the same flaw. Related to GitHub issues 464 and 465.

## Acceptance criteria

1. The guide states which analyze checks exit with 2 for an unreadable entity file and for an unreadable relation file.
2. Both CI examples fail when `rela analyze` exits with a code other than 0.
3. No behaviour changes.
