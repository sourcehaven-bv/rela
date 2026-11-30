---
id: IMPL-FHTBURF
type: implementation-checklist
title: 'Implementation: Add a Hooks docs page that maps events to rela features'
started: "2026-11-29"
completed: "2026-11-29"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Development

- [x] ~~Unit tests written for new code~~ (N/A: documentation only)
- [x] ~~Integration tests written (test full flow, not just units)~~ (N/A: documentation only; recipes run by hand, see evidence)
- [x] Happy path implemented
- [x] Edge cases from planning handled
- [x] ~~Error handling in place (errors surfaced, not swallowed)~~ (N/A: documentation only)

## Test Quality

- [x] ~~Using fixture builders or factories for test data~~ (N/A: no tests)
- [x] ~~No hardcoded values in assertions when object is in scope~~ (N/A: no tests)
- [x] ~~Only specifying values that matter for the test~~ (N/A: no tests)
- [x] ~~Interpolated values constructed from objects, not hardcoded~~ (N/A: no tests)
- [x] ~~Property comparisons use original object, not hardcoded strings~~ (N/A: no tests)

## Manual Verification

- [x] Feature manually tested end-to-end
- [x] Each acceptance criterion verified with test scenario from planning
- [x] Edge cases manually verified

**Verification Evidence:** In a scratch project: score 12 computed from 3 and 4;
done without resolution refused by done-needs-resolution, accepted with it;
closed_on stamped; owner mail delivered through a script transport to a local
listener; tracker POST received on create and each update; checklist created on
in-progress, still one after re-entry; blocked true on link, false on unlink;
scheduler first run archived a ticket closed 2026-09-01; Reopen action via `POST
/api/v1/_action/reopen-ticket` reopened a done ticket and returned 403
action_not_available on an open one. The documented schema and smtp mail.yaml
pass `rela validate`. `mkdocs build --strict` passes; all 11 anchors resolve.

## Quality

- [x] Code follows project patterns (check similar code)
- [x] ~~Checked for DRY opportunities~~ (N/A: documentation only; recipes link to reference sections instead of repeating them)
- [x] No security issues introduced
- [x] ~~No silent failures (errors logged AND returned)~~ (N/A: documentation only)
- [x] No debug code left behind
