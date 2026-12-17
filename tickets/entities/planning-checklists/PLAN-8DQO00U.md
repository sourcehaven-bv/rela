---
id: PLAN-8DQO00U
type: planning-checklist
title: 'Planning: Model packages 1: config pipeline core'
started: "2026-12-16"
completed: "2026-12-16"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Understanding

- [x] Problem/requirements clearly understood
- [x] Scope defined (what's in/out documented below)
- [x] Acceptance criteria documented with specific test scenarios

**Scope:**

In: a leaf package `internal/configtree` (the Configure tree, allowlist and one
differ that classifies every change; `configedit.CheckEdit` becomes a filter
over it); a package `internal/configpipe` (virtual file overlay, `Step`, the
host step, `Run`, a result with per-step changes and blame); read-only CLI `rela
config steps`, `rela config diff`, `rela config blame`; an archguard test that
pins the direct `acl.LoadPolicy` and `metamodel.Load*` callers.

Out: any change to the runtime load path. With the host as the only step the
pipeline output is the host's files, so the load path stays as it is. Routing
every config read through the pipeline result lands with the first non-host step
(phase 2), where the archguard list is worked down. Package steps, Lua,
approvals: later phases.

**Acceptance Criteria:**
1. Loading is unchanged: no runtime code path changes; the full test suite passes.
2. `configedit.CheckEdit` returns exactly what it returned before for every existing test case.
3. `configtree.Diff` reports every added, changed, removed and reordered path with its class (editable, locked, protective).
4. `rela config steps` lists the host step with change counts per class.
5. `rela config diff host` lists the host step's changes; `--file` and `--class` filter them.
6. `rela config blame <path>` names the step that wrote the path.
7. A new direct `acl.LoadPolicy` or `metamodel.Load*` caller fails the archguard test.

## Research

- [x] For larger features: run `/research` to create a structured research doc
- [x] Searched for existing libraries that solve this problem
- [x] Checked codebase for similar patterns or reusable code
- [x] Looked for reference implementations in other projects
- [x] Reviewed relevant rela concepts for prior art

**Research Doc:** RES-DX8NU98

**Existing Solutions:**
- `internal/configedit` tree and allowlist: reused, extracted to a leaf.
- `config.Loader`: the read seam the host step reads through (`readServices.Config`).
- `internal/archguard` caller allowlists (TestIdentityEdgeCallers): pattern for pinning direct readers.
- Kustomize, Nix overlays: ordered transforms over config; informed the step model (see research).

## Approach

- [x] Technical approach chosen and documented
- [x] Approach builds on existing patterns (not reinventing)
- [x] Alternatives considered (document why rejected)
- [x] Dependencies identified (packages, APIs, types)

**Technical Approach:**
- Move `Map`, `FromYAML`, the JSON wire codec and the allowlist with its
checker from `configedit` to `configtree`. The checker emits every change with a
class; `CheckEdit` keeps only the non-editable ones, so its output is unchanged.
Changes carry the index path (as violations do) and an identity path for display
and blame.
- acl.yaml, schedules.yaml and mail-templates.yaml have no allowlist: every
key classifies as locked (fail closed).
- `configpipe.Files` is an overlay of path to bytes over a base loader.
The host step writes nothing; its delta is the diff from an empty tree to the
host's trees, computed on demand for the tooling.
- Rejected: always parsing and re-serialising host files (breaks anchors
and merge keys, shifts line numbers); a per-read decorator (repeats work, tears
across reloads).

**Files to modify:** internal/configtree/* (new),
internal/configedit/{tree,allowlist,merge,service,captures,triggers,flows,plan}.go,
internal/configpipe/* (new), internal/cli/config_pipeline.go (new),
internal/cli/kong.go, internal/archguard/configreaders_test.go (new),
.go-arch-lint.yml, .agents/rules/configedit.md.

## Security Considerations

- [x] Input sources identified (user input, config, external APIs)
- [x] Input validation approach defined (allowlist preferred over blocklist)
- [x] Security-sensitive operations identified (file access, auth, crypto)
- [x] Error handling doesn't leak sensitive information

**Input Sources & Validation:** Config files read through the project's config
loader (path validation and symlink rules already in `config`). Classification
uses the existing allowlist; unknown keys and unlisted files are locked (fail
closed). CLI arguments are a step name and a path, matched against known values
only.

**Security-Sensitive Operations:** None new: read-only CLI, no served endpoint,
no writes. The CheckEdit parity test guards the Configure write gate during the
extraction.

## Test Plan

- [x] Test scenarios documented for each acceptance criterion
- [x] Edge cases identified and documented
- [x] Negative test cases defined (invalid input, error conditions)
- [x] Integration test approach defined (not just unit tests)

**Test Scenarios:**
1. Existing test suite unchanged (load path untouched).
2. Existing configedit allowlist tests pass against the moved checker.
3. Table tests for `configtree.Diff`: editable change, locked addition, protective removal, reorder, list item without origin, identity paths.
4-6. CLI tests over a fixture project: steps summary, diff filters, blame of a
known path; JSON output.
4. Archguard test with the current caller allowlist.

**Edge Cases:** Missing optional files (no acl.yaml), empty documents, anchors
in a host file (diff reports the file as unparseable, the command does not fail
others), schema includes (classified as schema), unknown step name.

**Negative Tests:** Unknown step: error naming the known steps. Unknown blame
path: "no step wrote it". Malformed YAML: error naming the file and line.

## Risk Assessment

- [x] Technical risks assessed with mitigations
- [x] Security risks assessed (see Security Considerations)
- [x] Effort estimated (xs/s/m/l/xl)

**Risks:** Extraction changes Configure's write gate: mitigated by unchanged
tests and a parity check. Effort: l.

## Documentation Planning

- [x] User-facing docs identified (skip if internal refactor)
- [x] Docs-checklist will be created when entering implementation

**Documentation Impact:** CLI reference for `rela config` (generated from
docs-project); a short section on the config pipeline. AGENTS.md: the configtree
leaf and the rule that config readers go through the seam.

## Design Review

- [x] Run `/design-review` before starting implementation
- [x] All critical/significant findings addressed in plan

**Design Review Findings:** RR-D0NH7R5, RR-044ASLY, RR-J9GVMTT, RR-SMOI2GJ,
RR-L3NOB5J, RR-EAXC5PA, RR-5Z3KXLN, RR-LSZPADV, RR-4MA7LTN, RR-60PJZ5U,
RR-F0Y8OXT (deferred to phase 4), RR-ZSV3E6G, RR-1YAEC0Y, RR-XO2CKBB, RR-KAQ132K
