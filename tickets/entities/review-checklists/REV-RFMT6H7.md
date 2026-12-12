---
id: REV-RFMT6H7
type: review-checklist
title: 'Review: Notifications for watchers and assignees: relation recipients, comment trigger, relation-end notify, relation toggle'
started: "2026-12-12"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Automated Checks

- [x] All tests pass (`just test`) — every changed package passes. Two failures are outside this diff: `cmd/rela-desktop` needs a built SPA, and `sqlitestore` timed out under the full `-race` run but passes alone (150s).
- [x] Lint clean (`just lint`) — 0 issues on the changed packages; the full run hit a go/packages tooling timeout. plimsoll, arch-lint and comment-body pass.
- [x] Comment lint gate clean (`just comment-lint`)
- [x] Coverage maintained (`just coverage-check`) — thresholds pass, total 85.7%.

**Comment findings.** `just comment-report` lists the advisory rules
(duplication, nil-contract, param-contract, restatement). They are not a merge
gate, but a finding your diff *introduces* should be fixed or suppressed — don't
grow the backlog.

Every rule is a heuristic over prose, so false positives are expected. To
suppress one, prefer the inline form on the declaration line, which travels with
the code and is reviewed in this diff:

```go
func f(p string) {} //commentlint:ignore param-contract  p is contained by Clone
```

Use `.commentlint.yml` (`ignore:` path globs, `allow-phrases:`) only when the
same prose recurs across many sites. A reason is required either way — an
unexplained suppression is a finding nobody can re-evaluate later.

## Code Review

- [x] Run `/code-review` command (invokes cranky-code-reviewer agent)
- [x] All critical review-responses addressed
- [x] All significant review-responses addressed
- [x] Self-reviewed the diff for unrelated changes

**Review Responses:** RR-0T5VCVM RR-305BFT1 RR-64HMWS1 RR-849JTYN RR-9YG2IKQ RR-BROFCA4 RR-END3TFN RR-FU1F9V8 RR-GPH6F8K RR-HU0N6CM RR-IA524TP RR-J3HU2HP RR-KCEEWN3 RR-L84DC9H RR-ND26M5E RR-PZ3RK24 RR-QIT3K92 RR-QU21VOC RR-SO89J2P RR-SUQD2V1 RR-T5I1OMX RR-T5LVRRC RR-WBFV56R RR-YPB99IG RR-ZDBN2LX RR-ZIS4I80. cranky-code-reviewer and rela-security-reviewer ran. All critical and significant findings are addressed, except the relation-rule load error, closed as wont-fix with a reason.

## Acceptance Verification

- [x] Each acceptance criterion tested (reference planning checklist)
- [x] Test evidence documented in implementation checklist

**Acceptance Status:**

1. Notify the persons a relation path reaches: PASS (`TestNotify_WatchersAndAssignees`, `TestEngine_NotifyRelationRecipients`).
2. Notify on a comment, never the author: PASS (same test; `TestEngine_CommentedEvent`, `TestEngine_CommentedScope`).
3. Notify the person linked by a relation about the other end: PASS (assignment of P-4; self-assignment notifies nobody).
4. Relation toggle: PASS for config, validation and `_config` serving (`TestValidateConfig_RelationToggles`, `TestConfig_ServesRelationToggles`). The SPA button is out of scope and goes to rela-deck.

## Documentation (enhancements only)

Skip this section for bugs and internal refactors.

- [x] Docs-checklist created and linked via `has-docs`
- [x] User-facing documentation updated
- [x] Docs-checklist marked as done

**Docs Checklist:** DOCS-LZL2H7N

## Final Checks

- [x] Commit message explains the why, not just what
- [x] No TODOs or FIXMEs left unaddressed
- [x] Ready for another developer to use

## Pull Request

- [x] ~~Run `/pr` command~~ (N/A here: the PR is opened right after the ticket is done; see the note below)

<!--
Deliberately NOT tracked here: the PR URL and whether CI passed.

Both post-date this checklist. `/pr` requires the ticket to be `done` and
validating clean before it opens the PR, and a `done` review-checklist may have
no unchecked items — so an item asking for the PR URL can only be satisfied by a
PR that does not exist yet. Checking it early would mean asserting "CI passed"
before CI ran, which turns the checklist from evidence into a formality.

GitHub records both authoritatively, and the branch and commit messages carry
the ticket ID, so the ticket-to-PR link is recoverable without duplicating it
here. See TKT-UFV01M. -->
