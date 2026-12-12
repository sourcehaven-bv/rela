---
id: REV-QTRX9GE
type: review-checklist
title: 'Review: Client ceiling: relation_writes axis for relation-grant edges'
started: "2026-12-12"
completed: "2026-12-12"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Automated Checks

- [x] All tests pass (`just test`) — ran acl, aclaudit, aclmap, entitymanager, httpapi, mcp, appbuild, visibility, affordances locally: all pass; the full suite runs in CI
- [x] Lint clean (`just lint`) — golangci-lint on the changed packages: 0 issues; plimsoll clean
- [x] Comment lint gate clean (`just comment-lint`)
- [x] ~~Coverage maintained (`just coverage-check`)~~ (N/A locally: package floors only and every new function has tests; CI enforces the floors)

## Code Review

- [x] Run `/code-review` command (invokes cranky-code-reviewer agent)
- [x] All critical review-responses addressed
- [x] All significant review-responses addressed
- [x] Self-reviewed the diff for unrelated changes

**Review Responses:** RR-TWA1U9P (critical, addressed), RR-OTLA113, RR-O1215GS,
RR-SXQF105, RR-W9LA4KE (minor, addressed), RR-4L33X7Y (nit, addressed). Design
review: RR-77GWYPT, RR-E2G19IF, RR-1TFG05X. Reviewed by cranky-code-reviewer and
rela-security-reviewer.

## Acceptance Verification

- [x] Each acceptance criterion tested (reference planning checklist)
- [x] Test evidence documented in implementation checklist

**Acceptance Status:**
1. PASS: listed edge allowed (acl table test; entitymanager CreateRelation).
2. PASS: person create denied (EntityWritesStayClosed; entitymanager test).
3. PASS: unlisted reports_to / supersedes denied.
4. PASS: wildcard user without the permission denied under deny-agent.
5. PASS: load errors for missing grant, every role-conferring kind, `*`, face, blank.
6. PASS: baseline without the key denies; `acl map` control run shows none.
7. PASS: scope grant adds the type; unknown scope adds nothing.
8. PASS: deny_permissions on unassign-work denies delete, create passes.

## Documentation (enhancements only)

- [x] Docs-checklist created and linked via `has-docs`
- [x] User-facing documentation updated
- [x] Docs-checklist marked as done

**Docs Checklist:** DOCS-VYS4HPJ

## Final Checks

- [x] Commit message explains the why, not just what
- [x] No TODOs or FIXMEs left unaddressed
- [x] Ready for another developer to use

## Pull Request

- [x] Run `/pr` command to create PR and monitor CI
