---
id: PLAN-2MBWEAV
type: planning-checklist
title: 'Planning: Add pkg/relaserver and drop the Headless global'
started: "2026-12-01"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Understanding

- [x] Problem/requirements clearly understood
- [x] Scope defined (what's in/out documented below)
- [x] Acceptance criteria documented with specific test scenarios

**Scope:**
In: move cmd/rela-server into pkg/relaserver with Main and UI options; thin
cmd/rela-server; delete httpapi.Headless. Out: pkg/relaapp, rela-desktop
(TKT for part 3b), the pkg-only lint rule (part 4).

**Acceptance Criteria:**
1. cmd/rela-server is a thin main; TestServer_RefusesRunAsEnv calls Main.
2. pkg/relaserver non-test code imports no internal/dataentry; arch-lint and a CI forbid check pin it.
3. No WithUI: `/` is HeadlessRoot and collab 404 (TestHeadless_ServerWithoutUI).
4. WithUI plus WithCollab: UI root served, collab route on (TestServer_WithUI).
5. Refused options exit 2 (TestNewUIOptions, TestMain_UsageErrors).

## Research

- [x] For larger features: run `/research` to create a structured research doc
- [x] Searched for existing libraries that solve this problem
- [x] Checked codebase for similar patterns or reusable code
- [x] Looked for reference implementations in other projects
- [x] Reviewed relevant rela concepts for prior art

**Research Doc:** RES-68C6YOQ

**Existing Solutions:** functional options as in httpapi.RouterOption.

## Approach

- [x] Technical approach chosen and documented
- [x] Approach builds on existing patterns (not reinventing)
- [x] Alternatives considered (document why rejected)
- [x] Dependencies identified (packages, APIs, types)

**Technical Approach:** git mv, package rename, per-call FlagSet, exit codes
returned, ctx threaded to the serve loop, UI pieces as options. A WebUI struct
was rejected in design review (RR-OW48WKH).

**Files to modify:** cmd/rela-server, pkg/relaserver, internal/httpapi
headless files, internal/dataentry/staticshell.go, CI, justfile, arch-lint,
archguard allowlist, commentbody baseline, rule globs.

## Security Considerations

- [x] Input sources identified (user input, config, external APIs)
- [x] Input validation approach defined (allowlist preferred over blocklist)
- [x] Security-sensitive operations identified (file access, auth, crypto)
- [x] Error handling doesn't leak sensitive information

**Input Sources & Validation:** flags and env parsed by the same code; options validated in newUIOptions.

**Security-Sensitive Operations:** identity wiring unchanged; options take no binder, ACL, reader, store or DSN; the tenant shell gets data-entry.yaml bytes only.

## Test Plan

- [x] Test scenarios documented for each acceptance criterion
- [x] Edge cases identified and documented
- [x] Negative test cases defined (invalid input, error conditions)
- [x] Integration test approach defined (not just unit tests)

**Test Scenarios:** see acceptance criteria.

**Edge Cases:** empty args, -h, nil builder, empty build id, shell without UI.

**Negative Tests:** refused options and stray arguments exit 2.

## Risk Assessment

- [x] Technical risks assessed with mitigations
- [x] Security risks assessed (see Security Considerations)
- [x] Effort estimated (xs/s/m/l/xl)

**Risks:** a startup exit path lost in the move; mitigated by returning at each former exit point and by moved tests. Effort l.

## Documentation Planning

- [x] User-facing docs identified (skip if internal refactor)
- [x] ~~Docs-checklist will be created when entering implementation~~ (N/A: internal refactor, binary flags unchanged)

**Documentation Impact:** AGENTS.md entry-point line.

## Design Review

- [x] Run `/design-review` before starting implementation
- [x] All critical/significant findings addressed in plan

**Design Review Findings:** RR-OW48WKH, RR-EQ2W4R1, RR-N5RCR71, RR-0RRAM8W, RR-MLDKZOP, RR-M8FBAM3, RR-2GMDIP3, RR-2Y9E9ZB, RR-TSNV38Y, RR-A0NNS5C, RR-IGEUAUA, RR-PRB8TJH
