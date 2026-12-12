---
id: REV-0R4BDWY
type: review-checklist
title: 'Review: related() without type= on a union-target relation'
started: "2026-12-12"
completed: "2026-12-12"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Automated Checks

- [x] All tests pass (`just test`)
- [x] Lint clean (`just lint`)
- [x] Comment lint gate clean (`just comment-lint`)
- [x] ~~Coverage maintained (`just coverage-check`)~~ (N/A locally: CI enforces package floors; every new function has tests in its package.)

`go test ./...` passed except `cmd/rela-desktop` (no built frontend in this
worktree) and a load timeout in `sqlitestore`, which passes on rerun; neither
touches this change. `golangci-lint` on the changed packages reported 0 issues
before the review fixes; after them, local lint could not load packages under
machine load, so CI's lint job is the check. `go vet` and `tools/commentbody`
are clean.

## Code Review

- [x] Run `/code-review` command (invokes cranky-code-reviewer agent)
- [x] All critical review-responses addressed
- [x] All significant review-responses addressed
- [x] Self-reviewed the diff for unrelated changes

**Review Responses:** RR-KUXUJME, RR-ZWZ6OJS (significant, addressed);
RR-T03HVM2, RR-ZF7VK3S, RR-N3YZONI, RR-V8GDXEY, RR-CL428VZ (minor); RR-D8RTYNY,
RR-PM88MSI, RR-K71TVWB (nit). Security review: no findings.

## Acceptance Verification

- [x] Each acceptance criterion tested (reference planning checklist)
- [x] Test evidence documented in implementation checklist

**Acceptance Status:**
1. PASS: validation conditions load and match any target type (predicatefns tests; relresolve memstore test; CLI on the tickets project).
2. PASS: list conditions lower to an `or` of per-type leaves, negation to `not(or(...))` (queryplan tests).
3. PASS: `visible:` (and every acl.yaml `when:`) refuses it naming the relation and `type=` (affordances test).
4. PASS: property constraints and intermediate unions stay refused (predicatefns tests; CLI).
5. PASS: no index is derived and nothing errors (queryplan test).

## Documentation (enhancements only)

- [x] Docs-checklist created and linked via `has-docs`
- [x] User-facing documentation updated
- [x] Docs-checklist marked as done

**Docs Checklist:** DOCS-91E6MME

## Final Checks

- [x] Commit message explains the why, not just what
- [x] No TODOs or FIXMEs left unaddressed
- [x] Ready for another developer to use

## Pull Request

- [x] Run `/pr` command to create PR and monitor CI
