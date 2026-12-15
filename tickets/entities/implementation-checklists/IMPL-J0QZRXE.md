---
id: IMPL-J0QZRXE
type: implementation-checklist
title: 'Implementation: API conformance suite that runs without a UI'
started: "2026-12-07"
completed: "2026-12-07"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Development

- [x] Unit tests written for new code
- [x] Integration tests written (test full flow, not just units)
- [x] Happy path implemented
- [x] Edge cases from planning handled
- [x] ~~Error handling in place~~ (N/A: tests only)

## Test Quality

- [x] Using fixture builders or factories for test data
- [x] No hardcoded values in assertions when object is in scope
- [x] Only specifying values that matter for the test
- [x] Interpolated values constructed from objects, not hardcoded
- [x] Property comparisons use original object, not hardcoded strings

## Manual Verification

- [x] ~~Feature manually tested end-to-end~~ (N/A: tests only)
- [x] Each acceptance criterion verified with test scenario from planning
- [x] Edge cases manually verified

**Verification Evidence:**
1. `TestV1CreateEntity_ManualIDTakenIsRefused` (422, names the ID, stored entity unchanged).
2. `TestV1CreateEntity_RequiredFileThenUpload` (201 with `required_property_unset` warning, then upload sets the property).
3. `TestChannels_OfferFalseStillPostsOverAPI` (posts accepted; `_config` serves `offer: false`).
4. `TestConfigure_AddBoardColumn` (both files byte-exact; next generation serves the column).
5. `TestConfigure_ScreenEditsKeepTheRest` (three edits; rest of data-entry.yaml byte-identical).
6. `TestWatcher_GitCryptLockAndUnlock` (search drops the locked entity, old values not served, unlock restores and reindexes).
7. No test: the run view's waiting roles, branches and guard are served to every reader by design (`flowview.Actions.Manage` doc); only `Actions.Cancel`, `Actions.Retry`, `Job.Error` and `Tasks.Failed` depend on the manage permission. `TestFlowControl_ManagePermission` covers `Manage`, `Cancel` and `Retry`; `Job.Error` and `Tasks.Failed` are covered in `internal/appbuild/flow_jobs_test.go` and `internal/appbuild/flowsteps_withhold_internal_test.go`. The e2e spec checked UI hiding.
Every assertion was break-checked.

## Quality

- [x] Code follows project patterns (check similar code)
- [x] Checked for DRY opportunities
- [x] No security issues introduced
- [x] ~~No silent failures~~ (N/A: tests only)
- [x] No debug code left behind
