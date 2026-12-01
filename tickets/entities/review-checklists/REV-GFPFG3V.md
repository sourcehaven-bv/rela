---
id: REV-GFPFG3V
type: review-checklist
title: 'Review: Split data-entry UI config from the API config'
started: "2026-11-30"
completed: "2026-11-30"
status: done
---

- [x] All tests pass (`just test`) (go test ./internal/... ./cmd/... ./tools/... and sqlite-tagged dataentry, cli, projectsetup, httpapi pass)
- [x] Lint clean (`just lint`) (0 issues)
- [x] Comment lint gate clean (`just comment-lint`)
- [x] Coverage maintained (`just coverage-check`) (changed packages above floors; uiconfig 98.8%)
- [x] Run `/code-review` command (invokes cranky-code-reviewer agent)
- [x] All critical review-responses addressed
- [x] All significant review-responses addressed
- [x] Self-reviewed the diff for unrelated changes
- [x] Each acceptance criterion tested (reference planning checklist)
- [x] Test evidence documented in implementation checklist
- [x] ~~Docs-checklist created and linked via `has-docs`~~ (N/A: chore, no user-facing change)
- [x] ~~User-facing documentation updated~~ (N/A: no yaml or behaviour change)
- [x] ~~Docs-checklist marked as done~~ (N/A: no docs-checklist for a chore)
- [x] Commit message explains the why, not just what
- [x] No TODOs or FIXMEs left unaddressed
- [x] Ready for another developer to use
- [x] ~~Run `/pr` command to create PR and monitor CI~~ (N/A: PR is opened after done, TKT-UFV01M)
