---
id: PLAN-CE2UJYV
type: planning-checklist
title: 'Planning: Free the UI module tests from rela internals'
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

In: the five UI module test files that still import rela internals
(`appearance_gate_test.go`, `appearance_host_test.go`, `custom_test.go`,
`uiconfig/quickentry_test.go`, `uiconfig/uiconfig_test.go`), and the exemption
list in `internal/archguard/uimodule_test.go`, which becomes empty and is
removed.

Out: the nested Go module the ticket first proposed. rela cannot import a module
that requires rela, so `rela-server` with UI, the release pipeline, the desktop
packaging and CI would all have to move into `deck/` now and again into the new
repository later. The archguard test already pins the UI module's production
code to `pkg/`; with the tests clean it pins the whole module, which is what the
nested module would have proved. Also out:
`internal/httpapi/golden_fixture_test.go` and `internal/docscapture` (rela
importing the UI, the other direction) and `cmd/rela-server/ui.go`; they change
during the extraction, TKT-K1ZZX93.

**Acceptance Criteria:**
1. No file under `internal/dataentry` or `cmd/rela-desktop` imports a rela
package outside `pkg/` and the UI module itself. Test:
`TestUIModuleImportsOnlyPkg` passes with no exemption list.
2. The rewritten tests still check what they checked: the 403 body names
the permission, a symlink out of `custom/` is refused, an invalid palette gives
400, the quick-entry and about validators report the same messages. Test: `go
test ./internal/dataentry/...` green; each rewritten negative case fails when
its guard is removed.
3. The public `pkg/` API does not grow. Test: the pkg API snapshot is
unchanged.

## Research

- [x] ~~For larger features: run `/research`~~ (N/A: test refactor; RES-68C6YOQ covers the split)
- [x] ~~Searched for existing libraries~~ (N/A: uses the standard library's `os.Root`)
- [x] Checked codebase for similar patterns or reusable code
- [x] ~~Looked for reference implementations in other projects~~ (N/A: test refactor)
- [x] Reviewed relevant rela concepts for prior art

**Research Doc:** RES-68C6YOQ

**Existing Solutions:**
- `uihost.PermSettingsEdit` already mirrors `acl.PermSettingsEdit`, pinned by `TestUIHost_PermSettingsEditMatchesACL`.
- `uiconf.Source` is a public interface, so a test fake can stand in for a parsed `data-entry.yaml`; `uiconf.Config.UnmarshalYAML` decodes a document without rela's validator.
- `os.Root` (Go 1.24+) refuses names and symlinks that leave the root, like `rootfs`.

## Approach

- [x] Technical approach chosen and documented
- [x] Approach builds on existing patterns (not reinventing)
- [x] Alternatives considered (document why rejected)
- [x] Dependencies identified (packages, APIs, types)

**Technical Approach:**
- `appearance_gate_test.go`: `acl.PermSettingsEdit` becomes `uihost.PermSettingsEdit`.
- `appearance_host_test.go`: `customFS` reads through `os.OpenRoot(root)`, opened per call so a test may create `custom/` later. The fake palette rejects a non-hex accent with `uihost.ErrInvalidPalette`; rela's own palette tests keep the real rules.
- `custom_test.go`: a local `customDir = "custom"` constant replaces `project.CustomDir`.
- `uiconfig/quickentry_test.go`: a `fakeSource` implementing `uiconf.Source` replaces the `dataentryconfig.Config` literal.
- `uiconfig/uiconfig_test.go`: tests call the package's `validate` on a document decoded into `uiconf.Config`, instead of rela's `ValidateConfig` with a metamodel. That rela runs a registered UI validator is rela's test (`internal/dataentryconfig/ui_section_test.go`).
- `internal/archguard/uimodule_test.go`: delete `uiTestImportExemptions` and its checks.

Alternative rejected: add aliases (`Form`, `List`, `Action`, a `ValidateConfig`
wrapper) to `uiconf` so the tests compile unchanged. That grows the public API
for test convenience only.

**Files to modify:** the five test files above and
`internal/archguard/uimodule_test.go`.

## Security Considerations

- [x] Input sources identified (user input, config, external APIs)
- [x] Input validation approach defined (allowlist preferred over blocklist)
- [x] Security-sensitive operations identified (file access, auth, crypto)
- [x] Error handling doesn't leak sensitive information

**Input Sources & Validation:** no production code changes. The test helper for
`custom/` must refuse escapes as rela's `Host.Files` does, so the symlink tests
stay meaningful; `os.Root` does.

**Security-Sensitive Operations:** the `custom/` confinement tests and the
settings permission test. Each keeps its negative case.

## Test Plan

- [x] Test scenarios documented for each acceptance criterion
- [x] Edge cases identified and documented
- [x] Negative test cases defined (invalid input, error conditions)
- [x] ~~Integration test approach defined~~ (N/A: rela's integration tests are unchanged)

**Test Scenarios:** criterion 1: `go test ./internal/archguard -run
TestUIModuleImportsOnlyPkg`. Criterion 2: `go test ./internal/dataentry/...`,
and break-the-guard checks on the symlink, palette and quick-entry negatives.
Criterion 3: the pkg API snapshot test.

**Edge Cases:** `custom/` created after the helper (open the root per call);
`uiconf.New(nil)` as the empty config.

**Negative Tests:** symlink out of `custom/` refused; invalid palette gives 400;
unknown form, list and shortcut in quick entry reported.

## Risk Assessment

- [x] Technical risks assessed with mitigations
- [x] Security risks assessed (see Security Considerations)
- [x] Effort estimated (xs/s/m/l/xl)

**Risks:** a rewritten test could pass vacuously. Mitigation: break each guarded
check once and see the test fail. Effort: s.

## Documentation Planning

- [x] ~~User-facing docs identified~~ (N/A: internal test refactor)
- [x] ~~Docs-checklist will be created~~ (N/A: refactor ticket)

**Documentation Impact:** N/A. DEC-QN21QLD's order of work is updated to drop
the nested module.

## Design Review

- [x] ~~Run `/design-review` before starting implementation~~ (N/A: test-only change with no design surface; the scope decision is recorded above and in DEC-QN21QLD)
- [x] ~~All critical/significant findings addressed in plan~~ (N/A: no design review run)

**Design Review Findings:** N/A
