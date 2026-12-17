---
id: IMPL-WLTQK12
type: implementation-checklist
title: 'Implementation: Model packages 1: config pipeline core'
started: "2026-12-16"
completed: "2026-12-16"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Development

- [x] Unit tests written for new code
- [x] Integration tests written (test full flow, not just units)
- [x] Happy path implemented
- [x] Edge cases from planning handled
- [x] Error handling in place (errors surfaced, not swallowed)

## Test Quality

- [x] Using fixture builders or factories for test data
- [x] No hardcoded values in assertions when object is in scope
- [x] Only specifying values that matter for the test
- [x] Interpolated values constructed from objects, not hardcoded
- [x] Property comparisons use original object, not hardcoded strings

## Manual Verification

- [x] Feature manually tested end-to-end
- [x] Each acceptance criterion verified with test scenario from planning
- [x] Edge cases manually verified

**Verification Evidence:**
- `rela config steps` on examples/todo-app: `host trusted +552 ~0 -0 editable 475, locked 77, protective 0`; `-o json` gives the same counts.
- `rela config diff host --class locked` lists only locked changes (actions, version); `rela config diff nope` fails with `no step "nope"; steps: host`.
- `rela config blame app.yaml:navigation` lists the host step with identity paths (`navigation.[label=Inbox].label`).
- Tests: configtree.Diff table (editable, locked, protective, no allowlist, positional ref, no change), CheckEdit filter, configpipe Run (includes, missing include, undiffable anchors file, bad step lists, read errors, blame), CLI commands over a MemFS project, archguard pin. Existing configedit, relaserver, appbuild, cli and archguard suites pass unchanged.

## Quality

- [x] Code follows project patterns (check similar code)
- [x] Checked for DRY opportunities — repeated literals, expressions, or
patterns extracted to a helper / constant / type where it sharpens the contract
(don't extract for its own sake; AGENTS.md "three similar lines is better than a
premature abstraction" still holds)
- [x] No security issues introduced
- [x] No silent failures (errors logged AND returned)
- [x] No debug code left behind
