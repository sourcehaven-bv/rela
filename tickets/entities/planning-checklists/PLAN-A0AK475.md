---
id: PLAN-A0AK475
type: planning-checklist
title: 'Planning: Refuse to start when the secrets file is readable inside the sandbox'
started: "2026-12-12"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Understanding

- [x] Problem/requirements clearly understood
- [x] Scope defined (what's in/out documented below)
- [x] Acceptance criteria documented with specific test scenarios

**Scope:** In: the startup check `cmdexec.CheckProjectNotExposed` also refuses when a secrets file of the project (`.rela/secrets.yaml` when it is a regular file, and the systemd credential rela reads in its place) lies under a path every confined command can read: the Linux system paths and the operator read paths. Out: entity files of an fs project under `/usr` (single local user; not a server layout), host-config secrets shared across tenants, macOS (reads are not confined).

**Acceptance Criteria:**
1. A project with `.rela/secrets.yaml` under a system read path is refused, and the error names systemd credentials.
2. The same project without a secrets file starts.
3. The same project with its secrets in a systemd credential outside the readable paths starts.
4. A systemd credential under an operator read path is refused.

## Research

- [x] ~~For larger features: run `/research`~~ (N/A: small hardening)
- [x] ~~Searched for existing libraries~~ (N/A: extends an existing check)
- [x] Checked codebase for similar patterns or reusable code
- [x] ~~Looked for reference implementations~~ (N/A: extends an existing check)
- [x] Reviewed relevant rela concepts for prior art

**Research Doc:** N/A

**Existing Solutions:** `CheckProjectNotExposed`, `withResolved` and `within` in `internal/cmdexec/sandbox_options.go`; `secrets.sourcePath` picks the systemd credential when one exists.

## Approach

- [x] Technical approach chosen and documented
- [x] Approach builds on existing patterns (not reinventing)
- [x] Alternatives considered (document why rejected)
- [x] Dependencies identified (packages, APIs, types)

**Technical Approach:** Add `secrets.ProjectFiles(root)`, which returns both secrets files on disk: `.rela/secrets.yaml` when it is a regular file, and the systemd credential when one exists. A `secrets.yaml` left behind after a move to a credential is still returned, because it still holds secrets. `CheckProjectNotExposed` ends with `checkSecretsNotExposed`, which compares each of those files, symlinks resolved, against `sandboxSystemPaths` (the Linux system paths; empty elsewhere) and every purpose's operator list.

**Alternatives:** Hiding the project directory inside the sandbox (needs cmdexec to know the project per run); refusing every project under a system path (breaks projects whose secrets already come from systemd credentials). Jeroen chose the failsafe on the secrets file.

**Files to modify:** `internal/secrets/secrets.go`, `internal/cmdexec/sandbox_options.go`, `sandbox_linux.go`, `sandbox_darwin.go`, `sandbox_other.go`, tests, `docs/transforms.md`.

## Security Considerations

- [x] Input sources identified (user input, config, external APIs)
- [x] Input validation approach defined (allowlist preferred over blocklist)
- [x] Security-sensitive operations identified (file access, auth, crypto)
- [x] Error handling doesn't leak sensitive information

**Input Sources & Validation:** The project root and operator read paths come from the operator; `CREDENTIALS_DIRECTORY` from systemd. No request input.

**Security-Sensitive Operations:** A stat of the secrets file at startup. The error names the file path and the readable path, never a key or value; it goes to the operator at startup.

**Threat model:** An entity writer feeds a converter content that embeds a readable file (`\input{...}`) in an export. Today a secrets file under `/usr` is readable by every converter on Linux. After the change rela refuses to start in that layout. A file moved under a readable path after startup is not caught; only the operator can do that.

## Test Plan

- [x] Test scenarios documented for each acceptance criterion
- [x] Edge cases identified and documented
- [x] Negative test cases defined (invalid input, error conditions)
- [x] Integration test approach defined (not just unit tests)

**Test Scenarios:** `TestCheckProjectNotExposed_Secrets` covers criteria 1 to 4 with an overridden system path list; it also covers a credential with a leftover `secrets.yaml` and a `secrets.yaml` symlinked into a system path. `TestProjectFiles` covers which files are returned.

**Edge Cases:** No project root; no secrets file; a directory in place of the file; a credential present.

**Negative Tests:** Criteria 1 and 4.

## Risk Assessment

- [x] Technical risks assessed with mitigations
- [x] Security risks assessed (see Security Considerations)
- [x] Effort estimated (xs/s/m/l/xl)

**Risks:** A deployment with its project and secrets under `/usr` stops starting after the upgrade. That is intended; the error says how to fix it.

## Documentation Planning

- [x] User-facing docs identified (skip if internal refactor)
- [x] Docs-checklist will be created when entering implementation

**Documentation Impact:** `docs/transforms.md`, "Sandbox read paths".

## Design Review

- [x] Run `/design-review` before starting implementation
- [x] All critical/significant findings addressed in plan

**Design Review Findings:** Reviewed together with the code; see the review responses on the ticket.
