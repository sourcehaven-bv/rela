---
id: RR-O4SW2I3
type: review-response
title: Spurious watcher warning on case-only renames
finding: Every case-only rename logged that the old entity file is not at its own path.
severity: minor
resolution: Removed by the staleCaseAlias check, which skips the event before the parse.
status: addressed
---
