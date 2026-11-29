---
id: REV-B6G5IKH
type: review-checklist
title: 'Review: Configure on the SQLite and memory builds'
started: "2026-11-28"
completed: "2026-11-28"
status: done
---

## Automated Checks

- [x] Go tests pass on default, sqlite and memorybackend tags
- [x] golangci-lint, comment-lint and arch-lint show no new findings

## Code Review

- [x] cranky-code-reviewer review; findings folded into code and design note
- [x] Self-reviewed the diff for unrelated changes

## Acceptance Verification

- [x] Save, migration, reload, conflict, refused save and gate tested on sqlite and memory
- [x] Native Configure UI tests pass against a SQLite server

## Documentation (enhancements only)

- [x] Docs-checklist created and linked via `has-docs`
- [x] User-facing documentation updated
- [x] Docs-checklist marked as done

## Final Checks

- [x] No TODOs or FIXMEs left unaddressed
