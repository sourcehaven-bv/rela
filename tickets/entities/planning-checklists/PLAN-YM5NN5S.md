---
id: PLAN-YM5NN5S
type: planning-checklist
title: 'Planning: Leave stored values out of migrate data output'
started: "2026-12-20"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Understanding

- [x] Problem/requirements clearly understood
- [x] Scope defined (what's in/out documented below)
- [x] Acceptance criteria documented with specific test scenarios

**Scope:**

In scope: notes and errors of `rela migrate data` (dry run and `--apply`):
the `convert` and `canonicalize_dates` notes, `lua:` step errors and
`print()`, and the face-move error that listed relation properties. A
`--show-values` flag prints the values again.

Out of scope: `rela migrate adopt-face` notes; errors returned by a storage
backend; config names (type, property and relation names are not secret).

**Acceptance Criteria:**
1. A migration over an entity holding "Jansen" prints neither on stdout nor in
   the error, in dry run and with `--apply`, for `convert`,
   `canonicalize_dates` and a failing `lua:` step that prints and raises the
   value.
2. With `--show-values` the value appears.

## Research

- [x] ~~For larger features: run `/research`~~ (N/A: small output change)
- [x] ~~Searched for existing libraries~~ (N/A: string formatting only)
- [x] Checked codebase for similar patterns or reusable code
- [x] ~~Looked for reference implementations in other projects~~ (N/A: small output change)
- [x] Reviewed relevant rela concepts for prior art

**Research Doc:** N/A

**Existing Solutions:** the lua sandbox in `internal/datamigration/luastep.go`
already removes unsafe globals; `print` is gated the same way.

## Approach

- [x] Technical approach chosen and documented
- [x] Approach builds on existing patterns (not reinventing)
- [x] Alternatives considered (document why rejected)
- [x] Dependencies identified (packages, APIs, types)

**Technical Approach:** `Deps.ShowValues` reaches `Exec`. `Exec.valueText`
renders a stored value or a fixed placeholder; `Exec.scriptError` keeps a Lua
runtime error's line and hides its message; `Exec.gatePrint` makes `print()`
a no-op. Rejected: masking values in the CLI after the fact (best effort, the
devops filter already shows its limits).

**Files to modify:** `internal/datamigration/{values,run,steps,luastep,canonicalizedates}.go`,
`internal/cli/migrate_data.go`, tests, the CLI reference and data-migration guide.

## Security Considerations

- [x] Input sources identified (user input, config, external APIs)
- [x] ~~Input validation approach defined~~ (N/A: no new input)
- [x] Security-sensitive operations identified (file access, auth, crypto)
- [x] Error handling doesn't leak sensitive information

**Input Sources & Validation:** stored entity values, read by migration steps.

**Security-Sensitive Operations:** writing notes and errors that end up in
deploy logs; they no longer carry stored values by default.

## Test Plan

- [x] Test scenarios documented for each acceptance criterion
- [x] Edge cases identified and documented
- [x] Negative test cases defined (invalid input, error conditions)
- [x] Integration test approach defined (not just unit tests)

**Test Scenarios:** `internal/cli/migrate_data_values_test.go` runs the
command end to end for each step and both modes, and with `--show-values`.

**Edge Cases:** a Lua error without a position (table error value) reports no
line; a Lua syntax error is shown in full because it holds only source text.

**Negative Tests:** the failing `lua:` step must still fail, with the entity
id and line but without the value.

## Risk Assessment

- [x] Technical risks assessed with mitigations
- [x] Security risks assessed (see Security Considerations)
- [x] Effort estimated (xs/s/m/l/xl)

**Risks:** operators lose the Lua message by default; mitigated by
`--show-values` and the kept line number.

## Documentation Planning

- [x] User-facing docs identified (skip if internal refactor)
- [x] Docs-checklist will be created when entering implementation

**Documentation Impact:** docs/cli-reference.md and docs/data-migration.md.

## Design Review

- [x] ~~Run `/design-review` before starting implementation~~ (skipped: small output-only change; covered by the code review in REV-NX5FMCZ)
- [x] ~~All critical/significant findings addressed in plan~~ (N/A: no design review run)

**Design Review Findings:** N/A
