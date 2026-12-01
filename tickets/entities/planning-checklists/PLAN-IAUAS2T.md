---
id: PLAN-IAUAS2T
type: planning-checklist
title: 'Planning: Run before-save hooks in the entitymanager write path'
started: "2026-11-30"
completed: "2026-11-30"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Understanding

- [x] Problem/requirements clearly understood
- [x] Scope defined (what's in/out documented below)
- [x] Acceptance criteria documented with specific test scenarios

**Scope:** In: running the hook on caller creates and updates in `entitymanager`
(CreateEntity, CreateBatch, CreateLinked, UpdateEntity, PatchEntity), CAS with
one rerun, the audit label, the 422/500 mapping in data-entry. Out: cascade
writes, copy, conversion, restore, recreate and attachment stamps, which skip
the hook.

**Acceptance Criteria:**
1. Create and update apply the hook's change: `TestSaveHook_CreateAndUpdate`.
2. Batch and linked creates run the hook outside the store transaction: `TestSaveHook_BatchAndLinkedRunOutsideTx`.
3. A refusal is a validation error of type `hook`; a runtime error is `ErrHookFailed` without details: `TestSaveHook_Errors`, `TestWriteWriteRefused_Hook`.
4. A conflict reruns the hook once, a second conflict is a 409: `TestSaveHook_ConflictRerunsOnce`.
5. Inside a Tx the hook is refused; a cascade write skips it: `TestRunSaveHook_RefusedInsideTx`, `TestRunSaveHook_CascadeSkips`.
6. One audit record lists the caller's names and `hook:<name>: ...`.

## Research

- [x] For larger features: run `/research` to create a structured research doc
- [x] Searched for existing libraries that solve this problem
- [x] Checked codebase for similar patterns or reusable code
- [x] Looked for reference implementations in other projects
- [x] Reviewed relevant rela concepts for prior art

**Research Doc:** RES-CMIRNKV

**Existing Solutions:** `CreateHook`/`TxHooks` (prepare outside the Tx),
`patchWithRetry` and `casRetryAttempts`, `rejectComputedPatch`,
`updateEntitySummary`.

## Approach

- [x] Technical approach chosen and documented
- [x] Approach builds on existing patterns (not reinventing)
- [x] Alternatives considered (document why rejected)
- [x] Dependencies identified (packages, APIs, types)

**Technical Approach:** A consumer-side `SaveHooks` interface on `Deps`
(optional), adapted over `*savehook.Set` in appbuild. Free functions (the
Manager is at its method cap). Updates: `updateCore` runs the hook first when
asked; hooked `UpdateEntity` goes through the version-pinned loop with a fresh
clone per attempt. Creates: `hookCreate` runs before the Tx on the
template-merged values and carries an `entity.Patch` in `createCoreOpts`. A
conflict after a hook is wrapped as `hookedConflict`, which limits the retry
loop to two attempts.

**Files to modify:**
`internal/entitymanager/{savehook,manager,core,batch,linked}.go`,
`internal/appbuild/{appbuild,savehooks}.go`,
`internal/dataentry/write_handler.go`.

## Security Considerations

- [x] Input sources identified (user input, config, external APIs)
- [x] Input validation approach defined (allowlist preferred over blocklist)
- [x] Security-sensitive operations identified (file access, auth, crypto)
- [x] Error handling doesn't leak sensitive information

**Input Sources & Validation:** Entity values from the caller pass through the
hook. The hook output is checked by `rejectComputedPatch`, the file-property
refusal in savehook, and by the normal validation and `unique:` checks after it.

**Security-Sensitive Operations:** The hook change is a system write that
bypasses the caller's field gate (warned at load). Runtime error text goes to
the log only.

## Test Plan

- [x] Test scenarios documented for each acceptance criterion
- [x] Edge cases identified and documented
- [x] Negative test cases defined (invalid input, error conditions)
- [x] Integration test approach defined (not just unit tests)

**Test Scenarios:** See acceptance criteria.

**Edge Cases:** hook that changes nothing (no label); hook unsets a value;
hooked UpdateEntity skips the structural pre-check because the hook may fix it.

**Negative Tests:** refusal, runtime error, write inside a Tx, two conflicts.

## Risk Assessment

- [x] Technical risks assessed with mitigations
- [x] Security risks assessed (see Security Considerations)
- [x] Effort estimated (xs/s/m/l/xl)

**Risks:** A hooked update now uses CAS instead of last-writer-wins; acceptable
and documented. Effort m.

## Documentation Planning

- [x] User-facing docs identified (skip if internal refactor)
- [x] Docs-checklist will be created when entering implementation

**Documentation Impact:** `docs/flows.md` order and skipped paths, in
TKT-FSL55E3.

## Design Review

- [x] Run `/design-review` before starting implementation
- [x] All critical/significant findings addressed in plan

**Design Review Findings:** Two design reviews are recorded in RES-CMIRNKV
(findings C1 to C11); this plan follows the revised Option C.
