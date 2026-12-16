---
id: PLAN-Q25VFM6
type: planning-checklist
title: 'Planning: Rename the old config file inside a project database'
started: "2026-12-16"
completed: "2026-12-16"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Understanding

- [x] Problem/requirements clearly understood
- [x] Scope defined (what's in/out documented below)
- [x] Acceptance criteria documented with specific test scenarios

**Scope:** In: a rela API that renames a stored `data-entry.yaml` to `app.yaml`
in a project database, and an error that tells a stored old name from one on
disk. Out: the desktop dialog that calls it (rela-deck), and a `rela db` command
for it.

**Acceptance Criteria:**
1. A document that stores only `data-entry.yaml` is refused with an error that `IsOldConfigInDatabase` recognizes, and opens after `RenameOldConfig` (TestRenameOldConfig_Document).
2. The rename never replaces a stored `app.yaml` and reports a missing source (TestLoader_Rename).
3. A folder without a database has nothing to rename; an old name on disk is refused with the disk error; a stored old name in a folder database is renamed (TestRenameOldConfig_Folder).
4. A document open elsewhere is refused (TestRenameOldConfig_InUse).

## Research

- [x] ~~For larger features: run `/research` to create a structured research doc~~ (N/A: small change)
- [x] ~~Searched for existing libraries that solve this problem~~ (N/A: one SQL statement)
- [x] Checked codebase for similar patterns or reusable code
- [x] ~~Looked for reference implementations in other projects~~ (N/A: follows the File > Project Database actions)
- [x] Reviewed relevant rela concepts for prior art

**Research Doc:** N/A

**Existing Solutions:** `appbuild.PutProjectConfigFile` and the `runDatabaseOp`
actions in `pkg/localbackend` open the closed project's database the same way;
`rootfs.RenamedFrom` holds the renamed pairs.

## Approach

- [x] Technical approach chosen and documented
- [x] Approach builds on existing patterns (not reinventing)
- [x] Alternatives considered (document why rejected)
- [x] Dependencies identified (packages, APIs, types)

**Technical Approach:** `configsql.Loader.Rename` is one UPDATE guarded by NOT
EXISTS. `appbuild.RenameOldProjectConfig` opens the database once and renames
every pair from `rootfs`. `localbackend.RenameOldConfig` finds the project,
refuses an old name on disk, and maps a missing database to nothing renamed.
`configsql.Load` reports a stored old name with `ErrRenamedStored`.

Rejected: renaming automatically on open (changes a user's document without
asking); a transaction that reads and then writes (lock upgrade can fail).

**Files to modify:** `internal/rootfs/renamed.go`, `internal/config/renamed.go`,
`internal/config/configsql/configsql.go`,
`internal/appbuild/projectfiles_sqlite.go`, `pkg/localbackend/backend*.go`, the
pkg API golden, the desktop guide.

## Security Considerations

- [x] Input sources identified (user input, config, external APIs)
- [x] Input validation approach defined (allowlist preferred over blocklist)
- [x] Security-sensitive operations identified (file access, auth, crypto)
- [x] Error handling doesn't leak sensitive information

**Input Sources & Validation:** `path` from the desktop; names only from the
fixed `rootfs` pairs, validated by `validatePath`.

**Security-Sensitive Operations:** One row's path changes in the project
database, under the project's exclusive lock; no content is read, written or
logged.

## Test Plan

- [x] Test scenarios documented for each acceptance criterion
- [x] Edge cases identified and documented
- [x] Negative test cases defined (invalid input, error conditions)
- [x] Integration test approach defined (not just unit tests)

**Test Scenarios:** See the acceptance criteria; the localbackend tests open
real documents.

**Edge Cases:** both names stored; no database; old name on disk; invalid paths;
a cancelled context.

**Negative Tests:** stored target, missing source, invalid path, open elsewhere,
read error.

## Risk Assessment

- [x] Technical risks assessed with mitigations
- [x] Security risks assessed (see Security Considerations)
- [x] Effort estimated (xs/s/m/l/xl)

**Risks:** None beyond the reviewed ones. Effort: s.

## Documentation Planning

- [x] User-facing docs identified (skip if internal refactor)
- [x] Docs-checklist will be created when entering implementation

**Documentation Impact:** GUIDE-desktop: the rename offer.

## Design Review

- [x] Run `/design-review` before starting implementation
- [x] All critical/significant findings addressed in plan

**Design Review Findings:** RR-5Q3WG01, RR-RKM5MKV, RR-8EAMB1K, RR-XXXVNRI
