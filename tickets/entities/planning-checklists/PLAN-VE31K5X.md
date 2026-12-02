---
id: PLAN-VE31K5X
type: planning-checklist
title: 'Planning: hooks: key in flows.yaml with load checks'
started: "2026-11-30"
completed: "2026-11-30"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Understanding

- [x] Problem/requirements clearly understood
- [x] Scope defined (what's in/out documented below)
- [x] Acceptance criteria documented with specific test scenarios

**Scope:** In: the `hooks:` key of flows.yaml, its load checks, boot and reload,
`rela validate`, `rela flow validate`, the Configure review and the configedit
lock. Out: running the hook on a write (TKT-ELLWKUM).

**Acceptance Criteria:**
1. Every refused form is a load error naming the key: `TestParse_LoadErrors`.
2. A field-rule gap is a warning, not an error: `TestParse_WarnsOnFieldRule`.
3. A bad hook fails the boot, so a reload keeps the previous generation (`prepare()` returns the error).
4. `hooks.**` is locked in the Configure space: `TestAllowlist_ClassifiesEveryKey`.

## Research

- [x] For larger features: run `/research` to create a structured research doc
- [x] Searched for existing libraries that solve this problem
- [x] Checked codebase for similar patterns or reusable code
- [x] Looked for reference implementations in other projects
- [x] Reviewed relevant rela concepts for prior art

**Research Doc:** RES-CMIRNKV

**Existing Solutions:** flowcfg strict decode and `triggers.Parse` load checks;
`metamodel.AbstractTypes`, `ResolveAlias`, `entity.IsManagedName`; the
configedit allowlist.

## Approach

- [x] Technical approach chosen and documented
- [x] Approach builds on existing patterns (not reinventing)
- [x] Alternatives considered (document why rejected)
- [x] Dependencies identified (packages, APIs, types)

**Technical Approach:** A new leaf package `internal/savehook` parses `hooks:`
from the flows.yaml bytes, reads each file through a consumer-side `Files`
interface and compiles it with `lua.CompileHook`. appbuild loads it in
`prepare()` next to the triggers; the CLI and rela-server Validate call
`appbuild.CheckHookData`.

**Files to modify:** `internal/savehook/*`,
`internal/appbuild/{appbuild,savehooks}.go`,
`internal/cli/{flows,validate_flows}.go`, `cmd/rela-server/configure.go`,
`internal/configedit/allowlist.go`, `internal/flowcfg/raw.go`,
`.go-arch-lint.yml`.

## Security Considerations

- [x] Input sources identified (user input, config, external APIs)
- [x] Input validation approach defined (allowlist preferred over blocklist)
- [x] Security-sensitive operations identified (file access, auth, crypto)
- [x] Error handling doesn't leak sensitive information

**Input Sources & Validation:** flows.yaml and the hook files are operator
config. Paths must be `.lua` under `scripts/` without `..`.

**Security-Sensitive Operations:** Reading a project file named by config;
confined to `scripts/`. `capabilities` and `allow_acl_bypass` are refused.

## Test Plan

- [x] Test scenarios documented for each acceptance criterion
- [x] Edge cases identified and documented
- [x] Negative test cases defined (invalid input, error conditions)
- [x] Integration test approach defined (not just unit tests)

**Test Scenarios:** See acceptance criteria.

**Edge Cases:** an alias type name; a duplicate after alias resolution; `hooks:`
that is not a mapping; no `hooks:` at all.

**Negative Tests:** missing file, path outside scripts/, `..`, non-.lua, compile
error, non-literal pattern, unknown/managed/abstract type, unknown key.

## Risk Assessment

- [x] Technical risks assessed with mitigations
- [x] Security risks assessed (see Security Considerations)
- [x] Effort estimated (xs/s/m/l/xl)

**Risks:** A broken hook would stop a server boot; that is the intended
fail-closed behaviour and matches triggers. Effort s.

## Documentation Planning

- [x] User-facing docs identified (skip if internal refactor)
- [x] Docs-checklist will be created when entering implementation

**Documentation Impact:** `docs/flows.md` load checks, in TKT-FSL55E3.

## Design Review

- [x] Run `/design-review` before starting implementation
- [x] All critical/significant findings addressed in plan

**Design Review Findings:** Two design reviews are recorded in RES-CMIRNKV
(findings C1 to C11); this plan follows the revised Option C.
