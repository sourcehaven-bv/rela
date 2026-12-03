---
id: PLAN-FF65V9L
type: planning-checklist
title: 'Planning: Lua hook runtime mode for before-save hooks'
started: "2026-11-30"
completed: "2026-11-30"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Understanding

- [x] Problem/requirements clearly understood
- [x] Scope defined (what's in/out documented below)
- [x] Acceptance criteria documented with specific test scenarios

**Scope:** In: a hook mode in `internal/lua` (`CompileHook`, `HookProgram.Run`),
RE2 helpers, caps, deadline, refusal type. Out: `flows.yaml` wiring
(TKT-SAUN05F) and the write path (TKT-ELLWKUM).

**Acceptance Criteria:**
1. No value leaks from call N to call N+1 (globals, library tables, string metatable): `TestHook_NoLeakBetweenCalls`.
2. Removed functions are nil: `TestHook_RemovedFunctionsAreNil`.
3. A non-literal RE2 pattern is refused: `TestCompileHook_RefusesNonLiteralPatterns`.
4. A busy loop ends at the deadline; an input over the cap is refused: `TestHook_BusyLoopEndsAtDeadline`, `TestHook_InputOverCapRefused`.
5. Benchmark records the cost per call: `BenchmarkHookRun` (0.15 ms, 198 KB on an M1 Pro).

## Research

- [x] For larger features: run `/research` to create a structured research doc
- [x] Searched for existing libraries that solve this problem
- [x] Checked codebase for similar patterns or reusable code
- [x] Looked for reference implementations in other projects
- [x] Reviewed relevant rela concepts for prior art

**Research Doc:** RES-CMIRNKV

**Existing Solutions:** gopher-lua `parse`/`ast` (already used by
`internal/predicate`) for the literal-pattern check; Go `regexp` (RE2) for the
helpers; `newBoundedState` and `openSafeLibraries` in `internal/lua` for the
sandbox. PocketBase pb_hooks is the reference model.

## Approach

- [x] Technical approach chosen and documented
- [x] Approach builds on existing patterns (not reinventing)
- [x] Alternatives considered (document why rejected)
- [x] Dependencies identified (packages, APIs, types)

**Technical Approach:** Compile the chunk once to a shared `FunctionProto`. Each
`Run` builds a fresh bounded state, removes `getfenv`, `setfenv`,
`collectgarbage`, `require` and the four pattern functions, installs
`re.find`/`re.replace` over patterns compiled at load, and replaces `error` with
a function that raises a sentinel so a refusal is told apart from a runtime
error. A pooled state was rejected (design review C1).

**Files to modify:** `internal/lua/hook.go`, `internal/lua/hook_test.go`.

## Security Considerations

- [x] Input sources identified (user input, config, external APIs)
- [x] Input validation approach defined (allowlist preferred over blocklist)
- [x] Security-sensitive operations identified (file access, auth, crypto)
- [x] Error handling doesn't leak sensitive information

**Input Sources & Validation:** Entity values (user input) enter as strings
capped at 64 KiB. The hook code is operator config, parsed at load. RE2 patterns
are literals compiled at load; the runtime refuses any other pattern.

**Security-Sensitive Operations:** None: no bindings, no capabilities, no I/O.
Refusal text is capped at 500 characters with CR and LF removed.

## Test Plan

- [x] Test scenarios documented for each acceptance criterion
- [x] Edge cases identified and documented
- [x] Negative test cases defined (invalid input, error conditions)
- [x] Integration test approach defined (not just unit tests)

**Test Scenarios:** See acceptance criteria. Integration through the write path
is TKT-ELLWKUM.

**Edge Cases:** a refusal caught by `pcall` followed by a runtime error is a
runtime error; `("x"):find` through the string metatable is nil; list values; a
returned table instead of the global.

**Negative Tests:** non-literal, concatenated, aliased or invalid patterns;
unsupported output values; re.replace result over the cap.

## Risk Assessment

- [x] Technical risks assessed with mitigations
- [x] Security risks assessed (see Security Considerations)
- [x] Effort estimated (xs/s/m/l/xl)

**Risks:** Memory inside 20 ms is bounded only by the deadline (`..` and
tables); accepted in the design review (C5) and documented.

## Documentation Planning

- [x] User-facing docs identified (skip if internal refactor)
- [x] Docs-checklist will be created when entering implementation

**Documentation Impact:** `docs/lua-scripting.md` hook mode section, done in
TKT-FSL55E3.

## Design Review

- [x] Run `/design-review` before starting implementation
- [x] All critical/significant findings addressed in plan

**Design Review Findings:** Two design reviews are recorded in RES-CMIRNKV
("Design review" and "Design review of Option C", findings C1 to C11); this plan
follows the revised Option C.
