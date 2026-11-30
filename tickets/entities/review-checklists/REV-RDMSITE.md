---
id: REV-RDMSITE
type: review-checklist
title: 'Review: Link the docs site from the README'
started: "2026-11-30"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Automated Checks

- [x] ~~All tests pass (`just test`)~~ (N/A: one line of generated README text, no code)
- [x] ~~Lint clean (`just lint`)~~ (N/A: no Go code)
- [x] ~~Comment lint gate clean (`just comment-lint`)~~ (N/A: no Go code)
- [x] ~~Coverage maintained (`just coverage-check`)~~ (N/A: no Go code)

## Code Review

- [x] ~~Run `/code-review` command~~ (N/A: one-line docs change)
- [x] All critical review-responses addressed: none raised
- [x] All significant review-responses addressed: none raised
- [x] Self-reviewed the diff for unrelated changes

## Acceptance Verification

- [x] Each acceptance criterion tested: `just docs` regenerates README.md with the link

## Documentation (enhancements only)

- [x] ~~Docs-checklist created and linked via `has-docs`~~ (N/A: chore)
