---
id: PLAN-K4DAD2K
type: planning-checklist
title: 'Planning: API conformance suite that runs without a UI'
started: "2026-12-07"
completed: "2026-12-07"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Understanding

- [x] Problem/requirements clearly understood
- [x] Scope defined (what's in/out documented below)
- [x] Acceptance criteria documented with specific test scenarios

**Scope:**

A survey of all 121 e2e specs mapped every server-side assertion to a Go test.
All but seven are already covered by Go tests (apps, account, attachments,
channels, presence, comments, Configure renames, conflicts, remotes, read-only,
create/relations, faces and worlds, history, flows, pages, piles, templates).
This ticket adds Go tests for the seven that only the e2e suite guards:

1. A manual-ID create that reuses an existing ID is refused over HTTP (`POST /api/v1/{type}`) with a conflict status and a body that names the ID.
2. A create without a value for a required `type: file` property is accepted, and the upload to `/_attachments/{prop}` then succeeds.
3. A channel message type with `offer: false` is still accepted through `POST .../_channels/{room}/messages`.
4. One Configure save that adds an enum value to `schema.yaml` and a board column to `data-entry.yaml` writes both files.
5. Configure saves of a board column label, a list with several sort keys and filters, and a sidebar group with a `query_scope` write exactly those keys and leave the rest of `data-entry.yaml` byte-identical.
6. An entity file rewritten on disk while the server runs (git-crypt locked and unlocked) turns `inaccessible` and back through the watcher, without a restart.
7. The flow run view (`GET /api/v1/_flows/runs?subject=`) for a reader who only does a step leaves out waiting roles, branch, guard and cancel.

Out: UI-only specs; changing server behaviour. If a test shows the server does
not do what the spec assumed (the UI did it), the test is not weakened: the
finding is recorded and the behaviour is decided separately.

**Acceptance Criteria:** each of the seven has a Go test through the real HTTP
router (or the watcher for 6) that fails when the guarded behaviour is removed.

## Research

- [x] ~~For larger features: run `/research`~~ (N/A: the survey of e2e/tests is the research; its result is above)
- [x] ~~Searched for existing libraries~~ (N/A: tests only)
- [x] Checked codebase for similar patterns or reusable code
- [x] ~~Looked for reference implementations in other projects~~ (N/A)
- [x] Reviewed relevant rela concepts for prior art

**Research Doc:** N/A

**Existing Solutions:** the nearest tests are named in the survey:
`create_conflict_test.go`, `handlers_attachment_write_test.go`,
`channels_handler_test.go`,
`internal/configedit/{service,captures,merge}_test.go`, `inaccessible_test.go`,
`flowruntime_test.go`. The new tests reuse their fixtures.

## Approach

- [x] Technical approach chosen and documented
- [x] Approach builds on existing patterns (not reinventing)
- [x] Alternatives considered (document why rejected)
- [x] Dependencies identified (packages, APIs, types)

**Technical Approach:** one test per behaviour, next to the closest existing
test, through the router with the same identity binding the server uses.
Alternative rejected: a new top-level conformance package; the existing
per-package fixtures already build the real router.

**Files to modify:** new `_test.go` files in `internal/httpapi`,
`internal/configedit` (or `pkg/relaserver` for the HTTP save), and the watcher's
package for item 6.

## Security Considerations

- [x] Input sources identified (user input, config, external APIs)
- [x] Input validation approach defined (allowlist preferred over blocklist)
- [x] Security-sensitive operations identified (file access, auth, crypto)
- [x] Error handling doesn't leak sensitive information

**Input Sources & Validation:** tests only. Item 7 is a read-redaction check;
item 1 checks the conflict body names only the ID the caller sent.

**Security-Sensitive Operations:** none changed.

## Test Plan

- [x] Test scenarios documented for each acceptance criterion
- [x] Edge cases identified and documented
- [x] Negative test cases defined (invalid input, error conditions)
- [x] Integration test approach defined (not just unit tests)

**Test Scenarios:** the seven items above. **Edge Cases:** item 6 on a file
changed twice; item 7 for a manager too (fields present). **Negative Tests:**
item 1 conflict; item 6 locked file; item 7 hidden fields.

## Risk Assessment

- [x] Technical risks assessed with mitigations
- [x] Security risks assessed (see Security Considerations)
- [x] Effort estimated (xs/s/m/l/xl)

**Risks:** a watcher test can be flaky; use the package's existing event helpers
and bounded waits. Effort: m.

## Documentation Planning

- [x] ~~User-facing docs identified~~ (N/A: tests only)
- [x] ~~Docs-checklist will be created~~ (N/A: test ticket)

**Documentation Impact:** N/A

## Design Review

- [x] ~~Run `/design-review` before starting implementation~~ (N/A: tests only; no design surface)
- [x] ~~All critical/significant findings addressed in plan~~ (N/A)

**Design Review Findings:** N/A
