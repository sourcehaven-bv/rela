---
id: PLAN-WV2RVNO
type: planning-checklist
title: 'Planning: Per-transform read-only project paths in the sandbox'
started: "2026-12-12"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Understanding

- [x] Problem/requirements clearly understood
- [x] Scope defined (what's in/out documented below)
- [x] Acceptance criteria documented with specific test scenarios

**Scope:**
In: a `sandbox.read` list on each entry of `transforms:`, a `{project}`
placeholder, per-run read-only binds in cmdexec, load-time and run-time path
checks, a `rela validate` check, docs.
Out: document `command:` renders and attachment transform steps (they can
adopt `RunSpec.ReadOnly` later; documents after TKT-LP4EE8), files served only
from a packaged sqlite database, macOS read confinement.

**Acceptance Criteria:**
1. A transform reads a listed project file through `{project}`: engine test
   with a `cat {project}/templates/pdf/header.tex` command.
2. A read of a project file outside the list fails on Linux: sandbox test
   reading `.rela/secrets.yaml` and `entities/x.md` by absolute path.
3. A write to a listed file fails on Linux and macOS: sandbox test writing to
   the bound file; the host file is unchanged.
4. Load rejects absolute paths, `..`, dot segments, the root and data
   directories: metamodel table test.
5. Run time rejects a path that passes through a symlink or does not exist:
   transform test.

## Research

- [x] ~~For larger features: run `/research` to create a structured research doc~~ (N/A: options were weighed with Jeroen in the design discussion; option A chosen)
- [x] Searched for existing libraries that solve this problem
- [x] Checked codebase for similar patterns or reusable code
- [x] ~~Looked for reference implementations in other projects~~ (N/A: bubblewrap `--ro-bind` is the reference; flatpak uses the same)
- [x] Reviewed relevant rela concepts for prior art

**Research Doc:** N/A

**Existing Solutions:**
- Operator read paths per purpose (TKT-AM1IS7, `internal/cmdexec/sandbox_options.go`):
  host-level, refuse the project directory, shared by every transform.
- `unsafeReadPath` / `withResolved` / `within` in cmdexec: reused for the
  per-run paths.
- Options weighed: copy into work dir, snapshot into a read-only sibling,
  overlays (bwrap `--ro-overlay`), operator paths, inline YAML. Mount chosen:
  only the operator or desktop user can write the project directory, so the
  symlink race a copy would avoid is not a threat.

## Approach

- [x] Technical approach chosen and documented
- [x] Approach builds on existing patterns (not reinventing)
- [x] Alternatives considered (document why rejected)
- [x] Dependencies identified (packages, APIs, types)

**Technical Approach:**
- metamodel: `TransformDef.Sandbox.Read []string`. `validateTransforms` checks
  each entry with `CheckTransformReadPath` (relative, clean, no `..`, no dot
  segment, and under `templates/`: an allowlist, not a denylist of data
  directories) and canonicalizes it. A command using `{project}` without
  `sandbox.read`, or in `command[0]`, fails the load.
- transform: `Def.Read`. `Engine.Run` takes the project root next to the
  registry. Per run the engine resolves
  each entry under the symlink-resolved root, refuses a missing path or one
  whose resolved form differs (passes through a symlink), walks the tree
  (capped) and refuses dot-named descendants and nested project markers,
  substitutes
  `{project}` (also inside an argument) with the resolved root, and calls
  `Runner.RunWith` with `RunSpec.ReadOnly`.
- cmdexec: `RunSpec.ReadOnly` (absolute, checked by `unsafeReadPath`) goes to
  `Spec.ReadOnly`, separate from `ExtraReadOnly` (the macOS socket
  allowlist). Linux: `--ro-bind` (not `-try`) after `--tmpfs /tmp`. macOS: no profile
  change (reads allowed, writes outside the work dir denied). `validateSpec`
  refuses a read-only path that contains the writable dir.
- projectsetup: `rela validate` resolves every transform's read paths.

**Files to modify:**
internal/metamodel/{types.go,transforms.go}, internal/transform/{transform.go,
engine.go,registry_metamodel.go}, internal/cmdexec/{cmdexec.go,sandbox.go,
sandbox_linux.go}, internal/cli/render.go, internal/httpapi/export.go,
internal/projectsetup/validate.go, internal/cli/validate.go,
docs-project guide for transforms.

## Security Considerations

- [x] Input sources identified (user input, config, external APIs)
- [x] Input validation approach defined (allowlist preferred over blocklist)
- [x] Security-sensitive operations identified (file access, auth, crypto)
- [x] Error handling doesn't leak sensitive information

**Input Sources & Validation:**
- `sandbox.read` comes from `schema.yaml` (operator, locked in Configure).
  Shape checked at load; resolved and re-checked at each run.
- Entity bodies (untrusted) reach the converter, which can embed any readable
  file. So a listed path is readable by every entity writer: data directories
  and dot-directories (`.rela`, `.git`, `.env`) are refused.

**Security-Sensitive Operations:**
- Bind mounts: read-only, only resolved paths inside the project, checked by
  `unsafeReadPath` like operator paths. Symlinks inside a bound directory
  resolve inside the namespace, where the targets are absent.
- Export failures stay a logged 500; paths go to the log, not the response.

## Test Plan

- [x] Test scenarios documented for each acceptance criterion
- [x] Edge cases identified and documented
- [x] Negative test cases defined (invalid input, error conditions)
- [x] Integration test approach defined (not just unit tests)

**Test Scenarios:**
See acceptance criteria 1-5; sandbox tests run the real backend where it
exists (bwrap in CI, sandbox-exec on macOS).

**Edge Cases:**
- Trailing slash (`templates/pdf/`) canonicalized.
- Project root under `/tmp` (Linux CI): bind after `--tmpfs /tmp`.
- Project root itself a symlink (macOS `/var` → `/private/var`).
- Symlink inside a bound dir pointing at `.rela/secrets.yaml`: absent in the
  sandbox (Linux).

**Negative Tests:**
- `/etc`, `../x`, `.rela/secrets.yaml`, `templates/.env`, `.`, `entities`,
  `entities/x.md`, `` (empty), `templates/../entities`.
- `{project}` without `sandbox.read`.
- Missing path, symlinked path at run time.

## Risk Assessment

- [x] Technical risks assessed with mitigations
- [x] Security risks assessed (see Security Considerations)
- [x] Effort estimated (xs/s/m/l/xl)

**Risks:**
- Engine switches from `Run` to `RunWith`, so on macOS the command's working
  directory becomes the run's temp dir (Linux already chdirs there). A command
  naming a program by relative path would break; documented.
- Allowlist under `templates/` is narrower than "anywhere in the project";
  widening it later is a load-check change only.
- Effort: m.

## Documentation Planning

- [x] User-facing docs identified (skip if internal refactor)
- [x] Docs-checklist will be created when entering implementation

**Documentation Impact:**
- docs/transforms.md (via docs-project guide): `sandbox.read`, `{project}`,
  refused paths, macOS note.

## Design Review

- [x] Run `/design-review` before starting implementation
- [x] All critical/significant findings addressed in plan

**Design Review Findings:** RR-Y4Y9SH4, RR-8NI6EEC (significant, addressed);
RR-75ZHZIG, RR-4X3GQZT, RR-6KXEUY4, RR-GR8XQKB, RR-TIF2ATB (addressed);
RR-NJ3YQC0 (deferred, pre-existing).
