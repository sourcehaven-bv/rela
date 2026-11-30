---
id: PLAN-IB2T99E
type: planning-checklist
title: 'Planning: Add rela migrate diff: schema diff against a git ref'
started: "2026-11-29"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Understanding

- [x] Problem/requirements clearly understood
- [x] Scope defined (what's in/out documented below)
- [x] Acceptance criteria documented with specific test scenarios

**Scope:** In: `rela migrate diff [--ref] [--write|--stdout] [-o json]`,
git-tree reader, docs. Out: diffing non-shape config (labels, views, forms),
diffing two arbitrary refs, applying migrations.

**Acceptance Criteria:**
<!-- Each criterion must have a concrete test scenario -->
1. No change at HEAD prints "no schema shape change" and drafts nothing (TestMigrateDiff/no change).
2. Rename and retype are listed by tier (TestMigrateDiff/rename and retype listed).
3. `--write` drafts a parseable migration with rename_property and convert (TestMigrateDiff/write drafts migration).
4. Missing schema at ref lists everything added; unknown ref errors.
5. Works on `tickets/` from a git worktree (manual run).

## Research

- [x] For larger features: run `/research` to create a structured research doc
- [x] Searched for existing libraries that solve this problem
- [x] Checked codebase for similar patterns or reusable code
- [x] Looked for reference implementations in other projects
- [x] Reviewed relevant rela concepts for prior art

**Research Doc:** N/A (reuses existing generator)

**Existing Solutions:** schema-diff commands in database tooling (idea source). Reuses
`metamodel.CompareShapes` and `datamigration.Generate`
(internal/datamigration/generate.go) and the git binary
(internal/git/treefs.go). go-git was tried first and rejected: it refuses
repositories with `extensions.worktreeConfig`, which git worktrees use.

## Approach

- [x] Technical approach chosen and documented
- [x] Approach builds on existing patterns (not reinventing)
- [x] Alternatives considered (document why rejected)
- [x] Dependencies identified (packages, APIs, types)

**Technical Approach:** `git.OpenTreeFS(dir, ref)` serves a commit's files as a
read-only `storage.FS`. The CLI loads the ref's schema through
`metamodel.LoadWithoutMigrationCheck` over it, compares shape projections with
the live schema, prints by tier, and on `--write` calls `Generate(refShape,
live)`. Warns when the store's recorded shape differs from the ref's.
`OpenTreeFS` runs `git rev-parse`, `git ls-tree` and `git cat-file` with a fixed
program name, no shell, the project directory as working directory and the
environment from `cmdexec.Environ()`. Alternative rejected: go-git (refuses
worktreeConfig repositories).

**Files to modify:** internal/git/treefs.go, internal/cli/migrate_diff.go,
internal/cli/migrate.go, kong.go, identity.go, .go-arch-lint.yml, docs guides.

## Security Considerations

- [x] Input sources identified (user input, config, external APIs)
- [x] Input validation approach defined (allowlist preferred over blocklist)
- [x] Security-sensitive operations identified (file access, auth, crypto)
- [x] Error handling doesn't leak sensitive information

**Input Sources & Validation:** Threat model: operator shell only. Inputs: (1)
`--ref`: allowlisted to git revision characters with no leading dash, passed
after `--end-of-options` to `git rev-parse --verify`; unknown ref is an error.
(2) The project directory: used as the process working directory, never as an
argument. (3) The schema at the ref, including its include paths, is UNTRUSTED
(it can come from any branch): include paths are mapped into the tree and passed
after `--` to `git ls-tree`, a path outside the worktree is not-exist, and every
name in the shape (types, properties including table-row fields, relations and
their endpoints, faces, enum values, type values) holding a control character or
a YAML line break (U+0085, U+2028, U+2029) is refused by
`datamigration.CheckDraftNames`, which `Generate` itself calls. Every name
written into a step line, active or commented, is emitted bare only when it
matches `^[A-Za-z0-9][A-Za-z0-9_./-]*$` and JSON-quoted otherwise. Together
these mean a name cannot start a new line or close a flow mapping, so it cannot
inject a step; TODO comment lines carry names too, but without a line break a
name stays inside its comment. Git runs with a 30 s timeout and the environment
from `cmdexec.Environ()`, which withholds RELA_TOKEN_KEY and RELA_DATABASE_URL.
Outputs: the printed diff (schema names, not secret) and one new draft file
under migrations/, never overwritten. The store is only read (the recorded
shape).

**Security-Sensitive Operations:** One file write under migrations/, refusing to
overwrite. No store writes; the tree reader refuses writes.

## Test Plan

- [x] Test scenarios documented for each acceptance criterion
- [x] Edge cases identified and documented
- [x] Negative test cases defined (invalid input, error conditions)
- [x] Integration test approach defined (not just unit tests)

**Test Scenarios:** See acceptance criteria; TestTreeFS covers HEAD, HEAD~1,
missing file, outside-worktree path, bad and empty ref, refused write, non-repo.

**Edge Cases:** Schema absent at ref, project in a repo subdirectory, git
worktree `.git` file, symlinked temp dirs, old config syntax at ref.

**Negative Tests:** Unknown ref, empty ref, non-repo directory, write through
TreeFS.

## Risk Assessment

- [x] Technical risks assessed with mitigations
- [x] Security risks assessed (see Security Considerations)
- [x] Effort estimated (xs/s/m/l/xl)

**Risks:** Draft from a ref that differs from the recorded store shape: warned
(RR-UR0L81B). Effort m.

## Documentation Planning

For enhancements: identify what documentation needs updating.

- [x] User-facing docs identified (skip if internal refactor)
- [x] Docs-checklist will be created when entering implementation

**Documentation Impact:** GUIDE-data-migration, GUIDE-cli-reference.

## Design Review

- [x] Run `/design-review` before starting implementation
- [x] All critical/significant findings addressed in plan

**Design Review Findings:** RR-UR0L81B, RR-858ZLVB, RR-6RLQFD0, RR-JHMNC8Q (all
addressed)
