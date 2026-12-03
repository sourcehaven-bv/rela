---
id: PLAN-UP9IA9D
type: planning-checklist
title: 'Planning: Guard the UI module boundary on pkg/'
started: "2026-12-01"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Understanding

- [x] Problem/requirements clearly understood
- [x] Scope defined (what's in/out documented below)
- [x] Acceptance criteria documented with specific test scenarios

**Scope:**
In: archguard tests for UI module imports and pkg signatures; remove relaapp import of uiconfig. Out: moving the git token (TKT-SSI1H7W), the module split itself.

**Acceptance Criteria:**
1. A UI file importing a rela internal fails test 1.
2. A pkg signature naming store/acl/binder shape fails test 2 (fixtures).
3. go list -deps of pkg/... has no internal/dataentry under all tag sets.

## Research

- [x] For larger features: run `/research` to create a structured research doc
- [x] Searched for existing libraries that solve this problem
- [x] Checked codebase for similar patterns or reusable code
- [x] ~~Looked for reference implementations in other projects~~ (N/A: repo-specific guard)
- [x] Reviewed relevant rela concepts for prior art

**Research Doc:** RES-68C6YOQ

**Existing Solutions:**
<!-- Document what you found:
- Libraries considered (with pros/cons, why chosen or rejected)
- Similar patterns in codebase (file:line references)
- Reference implementations that inspired the approach
- Relevant concepts from rela-docs or rela-issues-and-design-tickets
-->

## Approach

- [x] Technical approach chosen and documented
- [x] Approach builds on existing patterns (not reinventing)
- [x] Alternatives considered (document why rejected)
- [x] Dependencies identified (packages, APIs, types)

**Technical Approach:**
# PR 4 design: guard the UI module boundary (TKT-87UTIW8)

Two archguard tests in internal/archguard, plus a comment in .go-arch-lint.yml:

1. TestUIModuleImportsOnlyPkg: `go list -deps=false -f '{{.ImportPath}} {{.Imports}}'` (non-test imports) for
   ./internal/dataentry/... and ./cmd/rela-desktop/... under the tag sets "", "headless", "sqlite" and "postgres".
   Any import under github.com/Sourcehaven-BV/rela/ must start with .../pkg/ or .../internal/dataentry (the module itself).
   Also: nothing under pkg/ imports internal/dataentry (the dependency runs one way).
   Independent of the arch-lint yaml, so widening a mayDependOn list cannot silently pass.
2. TestPkgSignaturesNameNoCollaborators: load export data for pkg/... (reuse exportData/importer from pkgapi_test.go).
   For every exported object in each pkg package: func and method signatures (params, results, receivers),
   exported struct fields (recursively through named types defined in pkg), interface methods, type definitions and
   aliases. Resolve aliases (types.Unalias). Fail when any named type reached is defined in one of:
   internal/store/**, internal/acl/**, internal/visibility, internal/tracer, internal/search/**, internal/entitymanager,
   internal/appbuild (covers the identity binder and Services), internal/principal resolvers? (principal.Principal is a
   value type; allow), internal/httpapi. Allowed: metamodel, dataentryconfig, entity value types, uiconf.
   The walk stops at named types outside pkg/ (only their identity is checked), so allowed value types do not drag
   in their internals.
3. .go-arch-lint.yml: comment on dataentry, dataentryuiconfig and cmdDesktop that their lists may name pkg components only
   (plus dataentry's own), pinned by test 1.

Threat model: the tests guard against a future change that hands a UI module (or an external importer of pkg/) a
store, ACL, reader or identity binder, which would let UI code bypass row gating or forge identity. No runtime
surface changes; no new input.

## Design review outcome (binding)
- One shared type walker (extract from pkgapi_test.go walkNamed) used by TestPkgAPISnapshot and the new guard: visits interface embedded types and union terms, type params and constraints (signatures, named, alias), alias type args, signature receivers. Fixture packages under internal/archguard/testdata (or built in-test with go/types from source) for: alias, embedded interface, embedded struct, func field, generic constraint, unexported result type, transitive through an allowed package.
- Test 2 walks the FULL closure. Named types outside pkg/ may come only from an allowlist with a reason each: entity, metamodel, dataentryconfig (+icondefs), actionproposal, ingestspec, git, localproject (only unexported fields; error if reached through exported surface... check what the snapshot shows and allow with reason if it is an alias target). Stdlib and third-party allowed. Fail on anything else.
- Fail on any func type in the closure identical to func(context.Context) (context.Context, error).
- Fail on `any`/empty interface in exported results and exported fields; parameters allowed.
- Deferred: dataentryconfig git.Config.Token field is allowlisted by exact name with follow-up TKT-SSI1H7W.
- Test 1 parses every .go file (parser.ImportsOnly, ignoring build tags) under internal/dataentry and cmd/rela-desktop; non-test files may import from rela only pkg/** and internal/dataentry/** (segment boundary). Test files: explicit exemption list that may only shrink (name each file, reason "phase 6"). Fail when no files are found. Module roots as one constant.
- Transitive check: `go list -deps` for ./pkg/... under tag sets "", headless, sqlite, postgres, memorybackend, "headless,sqlite": no internal/dataentry/** in deps.
- Fix first: pkg/relaapp must not import internal/dataentry/uiconfig. Replace QuickEntry with something the desktop can parse itself (e.g. the desktop calls uiconfig.Of on a config it gets from relaapp as a fresh copy, or relaapp returns the data-entry.yaml bytes for that one file). Keep it minimal and not an open-ended reader.
- Segment-boundary matching everywhere. Threat model note: ctx-borne identity is bound only at rela's edge; pkg options never take a ctx used for identity.


**Files to modify:**
internal/archguard (new test, shared walker), pkg/relaapp, cmd/rela-desktop/quickentry.go, .go-arch-lint.yml

## Security Considerations

- [x] Input sources identified (user input, config, external APIs)
- [x] Input validation approach defined (allowlist preferred over blocklist)
- [x] Security-sensitive operations identified (file access, auth, crypto)
- [x] Error handling doesn't leak sensitive information

**Input Sources & Validation:**
None: test-only guard plus one facade change.

**Security-Sensitive Operations:**
None at runtime.

## Test Plan

- [x] Test scenarios documented for each acceptance criterion
- [x] Edge cases identified and documented
- [x] Negative test cases defined (invalid input, error conditions)
- [x] Integration test approach defined (not just unit tests)

**Test Scenarios:**
Fixture tests per evasion; the guard runs green on the real tree.

**Edge Cases:**
<!-- List specific edge cases and expected behavior. Consider:
- Empty/null/missing values
- Boundary values (0, -1, MAX_INT)
- Special characters, unicode, null bytes
- Concurrent access
- Resource exhaustion
-->

**Negative Tests:**
Each evasion fixture must be reported by the walker.

## Risk Assessment

- [x] Technical risks assessed with mitigations
- [x] Security risks assessed (see Security Considerations)
- [x] Effort estimated (xs/s/m/l/xl)

**Risks:**
False positives on legitimate types: allowlist with reasons.

## Documentation Planning

For enhancements: identify what documentation needs updating.

- [x] User-facing docs identified (skip if internal refactor)
- [x] Docs-checklist will be created when entering implementation

**Documentation Impact:**
<!-- Which docs need updating? Check all that apply:
- [x] docs/metamodel.md - New metamodel features
- [x] docs/cli-reference.md - New/changed commands
- [x] docs/data-entry.md - UI changes
- [x] AGENTS.md - New patterns or conventions
- [x] README.md - Project-level changes
- [x] N/A - Internal change, no user-facing docs needed
-->

## Design Review

- [x] Run `/design-review` before starting implementation
- [x] All critical/significant findings addressed in plan

**Design Review Findings:** 15 review-responses on TKT-87UTIW8.
