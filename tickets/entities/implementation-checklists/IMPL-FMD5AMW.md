---
id: IMPL-FMD5AMW
type: implementation-checklist
title: 'Implementation: Notifications for watchers and assignees: relation recipients, comment trigger, relation-end notify, relation toggle'
started: "2026-12-12"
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
- `TestNotify_WatchersAndAssignees` (appbuild, real assembly): a status change by P-3 notifies assignee P-1 and watcher P-2, not P-3; assigning P-4 notifies P-4 about the task; assigning yourself notifies nobody; P-2's comment notifies P-1, P-3 and P-4, not P-2, with actor P-2 and reason `commented`.
- Engine: `TestEngine_NotifyRelationRecipients`, `TestEngine_CommentedEvent`, `TestEngine_CommentedScope`, `TestEngine_NotifyPersonTypeLoadErrors`, `TestEngine_NotifyAbstractPersonType`; `TestCheck` covers the relation-rule naming errors and the `end`/`about` pairing.
- Cascade: `internal/autocascade/notify_test.go` (union, dedupe, cap, about rows, SkipSelf). Comments: `hook_test.go`.
- Configure: `TestCheckTriggerACL` refuses a multi-hop notify `via`; Configure and `rela flow validate` now run the person-type check.
- `relation_toggles`: `TestValidateConfig_RelationToggles`, `TestRelationToggle_Ends`, `TestRelationTogglesWire`, `TestConfig_ServesRelationToggles`.
- Manual: `rela flow validate` passes on examples/basecamp, examples/todo-app and tickets. A scratch project shows the load errors for an inverse relation name and for a non-pile output on a `commented` rule, and validates once fixed.
- The SPA Follow button is out of scope here; it goes to rela-deck.

## Quality

- [x] Code follows project patterns (check similar code)
- [x] Checked for DRY opportunities — repeated literals, expressions, or
patterns extracted to a helper / constant / type where it sharpens the contract
(don't extract for its own sake; AGENTS.md "three similar lines is better than a
premature abstraction" still holds)
- [x] No security issues introduced
- [x] No silent failures (errors logged AND returned)
- [x] No debug code left behind
